import { readFile, mkdir, open, readdir } from 'node:fs/promises';
import { basename, join, resolve, relative, isAbsolute, sep } from 'node:path';
import { createHash } from 'node:crypto';
import { decodeSessionLog } from './private-session-codec.mjs';

const sha256 = value => createHash('sha256').update(value).digest('hex');
const within = (root, path) => { const part = relative(root, path); return part !== '..' && !part.startsWith('..' + sep) && !isAbsolute(part); };
const summary = text => ({ bytes: Buffer.byteLength(text), lines: text.split('\n').length, sha256: sha256(text) });
async function exclusive(path, value) {
  const handle = await open(path, 'wx', 0o600);
  try { await handle.writeFile(value); await handle.sync(); } finally { await handle.close(); }
}

// Deterministic extraction only. No story text, headings or excerpts may reach stdout.
export async function recoverDocument({ logPath, outputDir, targetName, workspaceRoot }) {
  if (basename(targetName) !== targetName || !targetName.endsWith('.md')) throw new Error('invalid_target');
  const raw = await readFile(logPath);
  const jsonl = decodeSessionLog(raw, logPath.endsWith('.zstd')).toString('utf8');
  await mkdir(outputDir, { mode: 0o700 });
  const candidates = [], diffs = [], calls = [], fingerprints = new Map();
  let rows = 0, matchingObjects = 0, objectBudget = 2000000;
  const target = path => typeof path === 'string' && basename(path.replaceAll('\\', '/')) === targetName;
  async function candidate(text, source, row) {
    if (typeof text !== 'string' || text.length === 0 || text.includes('\0')) return;
    const info = summary(text), fingerprint = info.sha256;
    if (fingerprints.has(fingerprint)) {
      fingerprints.get(fingerprint).sources.push({ source, row });
      return;
    }
    const version = String(candidates.length + 1).padStart(5, '0');
    const file = `version-${version}.md`;
    await exclusive(join(outputDir, file), text);
    const value = { version, file, ...info, sources: [{ source, row }] };
    fingerprints.set(fingerprint, value);
    candidates.push(value);
  }
  async function visit(value, row, depth = 0) {
    if (value === null || typeof value !== 'object' || depth > 40) return;
    if (--objectBudget < 0) throw new Error('object_budget_exceeded');
    if (!Array.isArray(value) && (target(value.path) || target(value.file_path))) {
      matchingObjects++;
      if (typeof value.before === 'string') await candidate(value.before, 'full-before', row);
      if (typeof value.after === 'string') await candidate(value.after, 'full-after', row);
      if (typeof value.content === 'string') {
        await candidate(value.content, 'write-argument-unverified', row);
        calls.push({ row, kind: 'write', path: value.file_path ?? value.path });
      }
      if (typeof value.old_string === 'string' && typeof value.new_string === 'string') {
        calls.push({ row, kind: 'edit', old: value.old_string, new: value.new_string, all: value.replace_all === true });
      }
      if (typeof value.oldText === 'string' && typeof value.newText === 'string') {
        diffs.push({ row, old: value.oldText, new: value.newText });
      }
    }
    for (const child of Object.values(value)) if (typeof child === 'object' && child !== null) await visit(child, row, depth + 1);
  }
  for (const line of jsonl.split('\n')) {
    if (!line.trim()) continue;
    const row = JSON.parse(line);
    await visit(row, rows++);
    // Native tool arguments are durably encoded as a JSON string, not an object.
    if (row.type === 'tool/call' && typeof row.data?.arguments === 'string') {
      let args;
      try { args = JSON.parse(row.data.arguments); } catch { continue; }
      await visit(args, rows - 1);
    }
  }
  const current = [];
  if (workspaceRoot) {
    const root = resolve(workspaceRoot);
    async function scan(path, depth = 0) {
      if (depth > 12) return;
      for (const entry of await readdir(path, { withFileTypes: true })) {
        if (entry.isSymbolicLink()) continue;
        const next = join(path, entry.name);
        if (!within(root, next)) throw new Error('invalid_workspace_path');
        if (entry.isDirectory() && !['node_modules', '.git', '.cache', 'generated', 'services'].includes(entry.name)) await scan(next, depth + 1);
        else if (entry.isFile() && entry.name === targetName) current.push(next);
      }
    }
    await scan(root);
    if (current.length === 1) await candidate(await readFile(current[0], 'utf8'), 'current-file', rows);
  }
  const manifest = {
    format: 1, created_at: new Date().toISOString(), source_sha256: sha256(raw), rows,
    matching_objects: matchingObjects, current_file_matches: current.length,
    candidates, reversible_hunks: diffs.length, edit_arguments: calls.filter(call => call.kind === 'edit').length,
    note: 'Argument-only candidates are not evidence of a successful write. Original files are unchanged.',
  };
  // Diffs are kept locally for a later verified reverse replay, never returned to the caller.
  await exclusive(join(outputDir, 'private-diffs.json'), JSON.stringify({ diffs, calls }));
  await exclusive(join(outputDir, 'versions.json'), JSON.stringify(manifest));
  return {
    ok: true, rows, matching_objects: matchingObjects, versions: candidates.length,
    full_before: candidates.filter(value => value.sources.some(source => source.source === 'full-before')).length,
    full_after: candidates.filter(value => value.sources.some(source => source.source === 'full-after')).length,
    reversible_hunks: diffs.length, edit_arguments: manifest.edit_arguments,
    current_file_matches: current.length,
    version_sizes: candidates.slice(-30).map(value => ({ version: value.version, bytes: value.bytes, lines: value.lines, sources: value.sources.slice(-3).map(source => ({ ...source })) })),
    original_modified: false,
  };
}

if (process.argv[1]?.endsWith('recover-private-document.mjs')) {
  try {
    console.log(JSON.stringify(await recoverDocument({ logPath: process.argv[2], outputDir: process.argv[3], targetName: process.argv[4], workspaceRoot: process.argv[5] })));
  } catch {
    console.error('private_document_extraction_failed');
    process.exitCode = 1;
  }
}
