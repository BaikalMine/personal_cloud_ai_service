import { readFile, mkdir, open } from 'node:fs/promises';
import { basename, join } from 'node:path';
import { createHash } from 'node:crypto';
import { decodeSessionLog } from './private-session-codec.mjs';

const sha = value => createHash('sha256').update(value).digest('hex');
const headings = text => [...text.matchAll(/^\s*#{0,6}\s*(?:\*\*)?(?:Глава|глава|Chapter|chapter)\s+(\d{1,2})\b[^\n]*/gm)];
async function exclusive(path, text) {
  const handle = await open(path, 'wx', 0o600);
  try { await handle.writeFile(text); await handle.sync(); } finally { await handle.close(); }
}

export async function recoverChapters({ logPath, currentPath, outputDir, targetName, checkpointDir }) {
  await mkdir(outputDir, { mode: 0o700 });
  const raw = await readFile(logPath);
  const rows = decodeSessionLog(raw, logPath.endsWith('.zstd')).toString('utf8').split('\n').filter(Boolean).map(line => JSON.parse(line));
  const matches = path => typeof path === 'string' && basename(path.replaceAll('\\', '/')) === targetName;
  const candidates = [], seen = new Map(), calls = new Map();
  async function collect(text, seq, source, whole = false) {
    if (typeof text !== 'string') return;
    const marks = headings(text);
    for (let index = 0; index < marks.length; index++) {
      const number = Number(marks[index][1]);
      if (number > 5 || !whole && index === marks.length - 1) continue;
      const section = text.slice(marks[index].index, marks[index + 1]?.index ?? text.length);
      const hash = sha(section), key = `${number}:${hash}`;
      if (seen.has(key)) {
        const record = seen.get(key);
        record.last_seq = Math.max(record.last_seq, seq);
        continue;
      }
      const file = `chapter-${number}-version-${String(candidates.length + 1).padStart(4, '0')}.md`;
      await exclusive(join(outputDir, file), section);
      const record = { chapter: number, file, bytes: Buffer.byteLength(section), lines: section.split('\n').length,
        first_seq: seq, last_seq: seq, source, sha256: hash };
      candidates.push(record); seen.set(key, record);
    }
  }
  for (const row of rows) {
    if (row.type === 'tool/call') {
      let args = row.data?.arguments;
      if (typeof args === 'string') { try { args = JSON.parse(args); } catch { continue; } }
      if (args && matches(args.file_path)) calls.set(row.data.callId, { args, name: row.data.name });
    }
    if (row.type !== 'tool/result' || row.data?.message?.isError === true) continue;
    const meta = row.data?.meta, call = calls.get(row.data?.message?.toolCallId);
    if (call?.name === 'write') await collect(call.args.content, row.seq, 'successful-write', true);
    if (call?.name === 'edit') {
      await collect(call.args.old_string, row.seq, 'successful-edit-before');
      await collect(call.args.new_string, row.seq, 'successful-edit-after');
    }
    if (!meta || !matches(meta.path)) continue;
    if (Array.isArray(meta.lines)) {
      const lines = meta.lines;
      if (lines.every((line, index) => typeof line.text === 'string' && (!index || line.number === lines[index - 1].number + 1))) {
        await collect(lines.map(line => line.text).join('\n'), row.seq, 'persisted-read-window', meta.offset === 1 && lines.length === meta.totalLines);
      }
    }
    if (Array.isArray(meta.diffs)) for (const diff of meta.diffs) if (matches(diff.path)) {
      await collect(diff.oldText, row.seq, 'persisted-diff-before');
      await collect(diff.newText, row.seq, 'persisted-diff-after');
    }
  }
  if (checkpointDir) {
    const manifest = JSON.parse(await readFile(join(checkpointDir, 'replay.json'), 'utf8'));
    for (const checkpoint of manifest.snapshots) {
      if (checkpoint.source === 'current-file') continue;
      await collect(await readFile(join(checkpointDir, checkpoint.file), 'utf8'), checkpoint.seq, 'exact-checkpoint', true);
    }
  }
  const current = await readFile(currentPath, 'utf8'), marks = headings(current);
  const baseline = marks.filter(mark => Number(mark[1]) <= 5).map((mark, index, selected) => ({
    chapter: Number(mark[1]), bytes: Buffer.byteLength(current.slice(mark.index, marks[marks.indexOf(mark) + 1]?.index ?? current.length)),
  }));
  const picked = [];
  for (let chapter = 0; chapter <= 5; chapter++) {
    const versions = candidates.filter(candidate => candidate.chapter === chapter);
    const largest = Math.max(0, ...versions.map(candidate => candidate.bytes));
    // This is a conservative candidate selection, NOT semantic approval of revisions.
    const substantial = versions.filter(candidate => candidate.bytes >= largest * 0.85).sort((a, b) => b.last_seq - a.last_seq || b.bytes - a.bytes);
    if (substantial.length) {
      const selected = substantial[0];
      await exclusive(join(outputDir, `chapter-${chapter}-recovered-candidate.md`), await readFile(join(outputDir, selected.file)));
      picked.push(selected);
    }
  }
  let assembled = false, tailPreserved = false;
  const tailStart = marks.find(mark => Number(mark[1]) >= 6)?.index;
  if (picked.length === 6 && tailStart !== undefined) {
    const preamble = current.slice(0, marks[0].index), tail = current.slice(tailStart);
    const sections = await Promise.all(picked.map(candidate => readFile(join(outputDir, candidate.file), 'utf8')));
    const recovered = preamble + sections.join('\n\n') + '\n\n' + tail;
    await exclusive(join(outputDir, 'restored-first-six-candidate.md'), recovered);
    tailPreserved = recovered.endsWith(tail) && sha(recovered.slice(-tail.length)) === sha(tail);
    assembled = true;
  }
  const manifest = { format: 1, source_sha256: sha(raw), created_at: new Date().toISOString(), candidates, picked,
    original_modified: false, assembled, tail_preserved: tailPreserved,
    requires_user_review: true, latest_approved_revision_proven: false,
    selection_policy: 'Latest observed substantial complete chapter, within 85% of its largest complete observed version. No text invented.' };
  await exclusive(join(outputDir, 'chapter-recovery.json'), JSON.stringify(manifest));
  return { ok: true, chapter_versions: candidates.length, recovered_chapters: picked.map(candidate => ({ chapter: candidate.chapter,
    bytes: candidate.bytes, lines: candidate.lines, last_seq: candidate.last_seq, source: candidate.source,
    current_bytes: baseline.find(value => value.chapter === candidate.chapter)?.bytes ?? 0 })),
    assembled, tail_preserved: tailPreserved, original_modified: false, requires_user_review: true, latest_approved_revision_proven: false };
}

if (process.argv[1]?.endsWith('recover-private-chapters.mjs')) {
  try { console.log(JSON.stringify(await recoverChapters({ logPath: process.argv[2], currentPath: process.argv[3], outputDir: process.argv[4], targetName: process.argv[5], checkpointDir: process.argv[6] }))); }
  catch { console.error('private_chapter_recovery_failed'); process.exitCode = 1; }
}
