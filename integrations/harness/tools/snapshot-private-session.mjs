import { constants } from 'node:fs';
import { open, readdir, mkdir, chmod, rename, unlink } from 'node:fs/promises';
import { join } from 'node:path';
import { createHash, randomUUID } from 'node:crypto';
import { setTimeout as sleep } from 'node:timers/promises';
import { decodeSessionLog } from './private-session-codec.mjs';

// Run with the source volume mounted read-only and a private backup destination.
export async function snapshotSession({ sourceRoot, backupRoot, sessionId }) {
  if (!/^session-[a-f0-9-]{36}$/.test(sessionId)) throw new Error('invalid_session_id');
  const matches = [];
  async function find(path, depth = 0) {
    if (depth > 6) return;
    for (const entry of await readdir(path, { withFileTypes: true })) {
      if (!entry.isDirectory() || entry.isSymbolicLink()) continue;
      const next = join(path, entry.name);
      if (entry.name === sessionId) matches.push(next);
      else await find(next, depth + 1);
    }
  }
  await find(sourceRoot);
  if (matches.length !== 1) throw new Error('session_not_unique_or_missing');
  await mkdir(backupRoot, { recursive: true, mode: 0o700 });
  await chmod(backupRoot, 0o700);
  const entries = (await readdir(matches[0], { withFileTypes: true }))
    .filter(entry => entry.isFile() && /^session(?:\.v[1-9]\d*)?\.jsonl(?:\.zstd)?$/.test(entry.name));
  if (!entries.length) throw new Error('session_log_missing');
  const files = [];
  for (const entry of entries) {
    let saved = false;
    for (let attempt = 0; attempt < 20 && !saved; attempt++) {
      const source = await open(join(matches[0], entry.name), constants.O_RDONLY | constants.O_NOFOLLOW);
      let bytes, stable;
      try {
        const before = await source.stat({ bigint: true });
        if (!before.isFile() || before.size > 512n * 1024n * 1024n) throw new Error('invalid_log_size');
        bytes = await source.readFile();
        const after = await source.stat({ bigint: true });
        stable = before.size === after.size && before.mtimeNs === after.mtimeNs && BigInt(bytes.length) === after.size;
      } finally { await source.close(); }
      if (!stable) { await sleep(250); continue; }
      try {
        decodeSessionLog(bytes, entry.name.endsWith('.zstd'));
      } catch { await sleep(250); continue; }
      const temporary = join(backupRoot, '.snapshot-' + randomUUID());
      const destination = join(backupRoot, entry.name);
      let output;
      try {
        output = await open(temporary, 'wx', 0o600);
        await output.writeFile(bytes);
        await output.sync();
        await output.close();
        output = undefined;
        // A snapshot directory is always fresh; never replace an older snapshot.
        const exclusive = await open(destination, 'wx', 0o600);
        await exclusive.close();
        await rename(temporary, destination);
      } finally {
        await output?.close();
        await unlink(temporary).catch(error => { if (error.code !== 'ENOENT') throw error; });
      }
      files.push({ file: entry.name, bytes: bytes.length, sha256: createHash('sha256').update(bytes).digest('hex') });
      saved = true;
    }
    if (!saved) throw new Error('stable_snapshot_unavailable');
  }
  const manifest = { format: 1, session_id: sessionId, created_at: new Date().toISOString(), files };
  const handle = await open(join(backupRoot, 'snapshot.json'), 'wx', 0o600);
  try { await handle.writeFile(JSON.stringify(manifest)); await handle.sync(); } finally { await handle.close(); }
  return { ok: true, log_files: files.length, bytes: files.reduce((sum, file) => sum + file.bytes, 0), compression_verified: true };
}

if (process.argv[1]?.endsWith('snapshot-private-session.mjs')) {
  try {
    const result = await snapshotSession({ sourceRoot: process.argv[2], backupRoot: process.argv[3], sessionId: process.argv[4] });
    console.log(JSON.stringify(result));
  } catch {
    console.error('private_snapshot_failed');
    process.exitCode = 1;
  }
}
