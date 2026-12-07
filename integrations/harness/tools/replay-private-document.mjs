import { readFile, mkdir, open } from 'node:fs/promises';
import { basename, join } from 'node:path';
import { createHash } from 'node:crypto';
import { decodeSessionLog } from './private-session-codec.mjs';

const normalize = text => text.replaceAll('\r\n', '\n');
const hash = text => createHash('sha256').update(text).digest('hex');
async function write(path, text) {
  const handle = await open(path, 'wx', 0o600);
  try { await handle.writeFile(text); await handle.sync(); } finally { await handle.close(); }
}

export function literalReplace(text, before, after, all = false) {
  if (typeof before !== 'string' || !before.length) throw new Error('empty_basis');
  const first = text.indexOf(before);
  if (first < 0) throw new Error('basis_missing');
  if (!all && text.indexOf(before, first + 1) >= 0) throw new Error('basis_ambiguous');
  return all ? text.split(before).join(after) : text.slice(0, first) + after + text.slice(first + before.length);
}

// Only native successful write/edit operations and persisted result diffs are replayed.
export async function replayDocument({ logPath, currentPath, outputDir, targetName }) {
  const bytes = await readFile(logPath);
  const rows = decodeSessionLog(bytes, logPath.endsWith('.zstd')).toString('utf8').split('\n').filter(Boolean).map(line => JSON.parse(line));
  const match = path => typeof path === 'string' && basename(path.replaceAll('\\', '/')) === targetName;
  const calls = new Map(), actions = [], groups = [], reads = [], timeline = [];
  const snapshots = [], seen = new Map();
  await mkdir(outputDir, { mode: 0o700 });
  async function snapshot(text, seq, source) {
    const digest = hash(text);
    if (seen.has(digest)) return seen.get(digest);
    const file = `checkpoint-${String(snapshots.length + 1).padStart(5, '0')}.md`;
    await write(join(outputDir, file), text);
    const info = { file, seq, source, bytes: Buffer.byteLength(text), lines: text.split('\n').length, sha256: digest };
    seen.set(digest, info);
    snapshots.push(info);
    return info;
  }
  for (const row of rows) {
    if (row.type === 'tool/call') {
      let args = row.data?.arguments;
      if (typeof args === 'string') { try { args = JSON.parse(args); } catch { continue; } }
      if (args && typeof args === 'object' && match(args.file_path)) calls.set(row.data.callId, { seq: row.seq, name: row.data.name, args });
    }
    if (row.type !== 'tool/result' || row.data?.message?.isError === true) continue;
    const call = calls.get(row.data?.message?.toolCallId), meta = row.data?.meta;
    if (call && ['write', 'edit'].includes(call.name)) actions.push({ ...call, seq: row.seq });
    if (!meta || !match(meta.path)) continue;
    if (Array.isArray(meta.diffs)) {
      const diffs = meta.diffs.filter(diff => match(diff.path) && (typeof diff.oldText === 'string' || diff.oldText === null) && typeof diff.newText === 'string');
      if (diffs.length) {
        groups.push({ seq: row.seq, diffs });
        timeline.push({ kind: 'mutation', seq: row.seq, diffs, call });
      }
    }
    if (Array.isArray(meta.lines) && Number.isSafeInteger(meta.totalLines) && meta.totalLines > 0) timeline.push({ kind: 'read', seq: row.seq, meta });
    if (meta.offset === 1 && Array.isArray(meta.lines) && meta.lines.length === meta.totalLines && meta.lines.every((line, index) => line.number === index + 1 && typeof line.text === 'string')) {
      reads.push({ seq: row.seq, text: meta.lines.map(line => line.text).join('\n') });
    }
  }
  // Rebuild from authoritative persisted hunks and combine adjacent read windows.
  let reconstructed, knownLines = [], expectedLines = 0, authoritativeApplied = 0, authoritativeGaps = 0, assembledReads = 0;
  for (const item of timeline) {
    if (item.kind === 'read') {
      const { meta } = item;
      if (expectedLines !== meta.totalLines) { knownLines = Array(meta.totalLines); expectedLines = meta.totalLines; }
      let conflict = false;
      for (const line of meta.lines) {
        if (!Number.isSafeInteger(line.number) || line.number < 1 || line.number > expectedLines || typeof line.text !== 'string') continue;
        if (knownLines[line.number - 1] !== undefined && knownLines[line.number - 1] !== line.text) conflict = true;
      }
      if (conflict) knownLines = Array(expectedLines);
      for (const line of meta.lines) if (Number.isSafeInteger(line.number) && line.number >= 1 && line.number <= expectedLines && typeof line.text === 'string') knownLines[line.number - 1] = line.text;
      if (Array.from(knownLines).every(line => typeof line === 'string')) {
        reconstructed = knownLines.join('\n');
        assembledReads++;
        await snapshot(reconstructed, item.seq, 'assembled-read-windows');
      }
      continue;
    }
    knownLines = []; expectedLines = 0;
    if (item.call?.name === 'write' && typeof item.call.args.content === 'string') {
      reconstructed = normalize(item.call.args.content);
      authoritativeApplied++;
    } else if (reconstructed !== undefined) {
      let next = reconstructed;
      try {
        for (const diff of item.diffs) {
          if (diff.oldText === null) {
            if (next.length !== 0) throw new Error('insertion_basis_missing');
            next = diff.newText;
          } else next = literalReplace(next, normalize(diff.oldText), normalize(diff.newText));
        }
        reconstructed = next;
        authoritativeApplied++;
      } catch { reconstructed = undefined; authoritativeGaps++; }
    } else { authoritativeGaps++; }
    if (reconstructed !== undefined) await snapshot(reconstructed, item.seq, 'persisted-diff-replay');
  }
  let state, forwardApplied = 0, forwardGaps = 0, reverseApplied = 0, reverseStoppedAt = null;
  for (const action of actions) {
    if (action.name === 'write' && typeof action.args.content === 'string') {
      state = normalize(action.args.content);
      forwardApplied++;
    } else if (action.name === 'edit' && state !== undefined && typeof action.args.new_string === 'string') {
      try { state = literalReplace(state, normalize(action.args.old_string), normalize(action.args.new_string), action.args.replace_all === true); forwardApplied++; }
      catch { state = undefined; forwardGaps++; }
    } else { forwardGaps++; continue; }
    if (state !== undefined) await snapshot(state, action.seq, 'successful-operation-replay');
  }
  const current = normalize(await readFile(currentPath, 'utf8'));
  const currentInfo = await snapshot(current, rows.at(-1)?.seq ?? 0, 'current-file');
  const matchesCurrent = state !== undefined && hash(state) === hash(current);
  state = current;
  for (const group of groups.toReversed()) {
    let next = state;
    try {
      for (const diff of group.diffs.toReversed()) {
        if (!diff.newText.length) {
          if (next.length !== 0) throw new Error('empty_inverse_basis');
          next = diff.oldText ?? '';
        } else next = literalReplace(next, normalize(diff.newText), normalize(diff.oldText ?? ''));
      }
    } catch { reverseStoppedAt = group.seq; break; }
    state = next;
    reverseApplied++;
    await snapshot(state, group.seq, 'exact-inverse-diff');
  }
  // Full read windows are line-normalized evidence, not byte-exact file backups.
  for (const read of reads) await snapshot(read.text, read.seq, 'full-read-window');
  const manifest = { format: 1, source_sha256: hash(bytes), created_at: new Date().toISOString(), current: currentInfo,
    successful_operations: actions.length, forward_applied: forwardApplied, forward_gaps: forwardGaps,
    forward_matches_current: matchesCurrent, inverse_groups: reverseApplied, inverse_stopped_at: reverseStoppedAt,
    full_read_windows: reads.length, authoritative_applied: authoritativeApplied, authoritative_gaps: authoritativeGaps, assembled_reads: assembledReads, snapshots };
  await write(join(outputDir, 'replay.json'), JSON.stringify(manifest));
  return {
    ok: true, successful_operations: actions.length, forward_applied: forwardApplied, forward_gaps: forwardGaps,
    forward_matches_current: matchesCurrent, inverse_groups: reverseApplied, inverse_stopped_at: reverseStoppedAt,
    full_read_windows: reads.length, checkpoints: snapshots.length, original_modified: false,
    authoritative_applied: authoritativeApplied, authoritative_gaps: authoritativeGaps, assembled_reads: assembledReads,
    largest_checkpoints: [...snapshots].sort((a, b) => b.bytes - a.bytes).slice(0, 10).map(({ file, seq, source, bytes, lines }) => ({ file, seq, source, bytes, lines })),
  };
}

if (process.argv[1]?.endsWith('replay-private-document.mjs')) {
  try { console.log(JSON.stringify(await replayDocument({ logPath: process.argv[2], currentPath: process.argv[3], outputDir: process.argv[4], targetName: process.argv[5] }))); }
  catch { console.error('private_document_replay_failed'); process.exitCode = 1; }
}
