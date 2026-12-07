import { constants } from 'node:fs';
import { copyFile, mkdir, chown, chmod, readFile, writeFile, realpath } from 'node:fs/promises';
import { join, resolve, relative, isAbsolute, sep } from 'node:path';
import { createHash } from 'node:crypto';
import { decodeSessionLog } from './private-session-codec.mjs';

try {
  const source = process.argv[2], workspace = process.argv[3], name = process.argv[4];
  if (!/^recovery-\d{8}-[a-f0-9]{12}$/.test(name)) throw new Error('invalid_name');
  let destinationRoot = resolve(workspace);
  if (process.argv[5]) {
    const log = process.argv[5];
    const header = JSON.parse(decodeSessionLog(await readFile(log), log.endsWith('.zstd')).toString('utf8').split('\n')[0]);
    if (typeof header.cwd !== 'string') throw new Error('session_workspace_missing');
    const part = relative('/workspace', resolve(header.cwd));
    if (isAbsolute(part) || part === '..' || part.startsWith('..' + sep)) throw new Error('invalid_session_workspace');
    destinationRoot = resolve(workspace, part);
    if (await realpath(destinationRoot) !== destinationRoot) throw new Error('session_workspace_symlink');
  }
  const folder = join(destinationRoot, name);
  await mkdir(folder, { mode: 0o700 });
  await chown(folder, 1000, 1000);
  const files = ['restored-first-six-candidate.md', ...Array.from({ length: 6 }, (_, index) => `chapter-${index}-recovered-candidate.md`)];
  for (const file of files) {
    const from = join(source, file), to = join(folder, file);
    await copyFile(from, to, constants.COPYFILE_EXCL);
    await chmod(to, 0o600); await chown(to, 1000, 1000);
    const digest = bytes => createHash('sha256').update(bytes).digest('hex');
    if (digest(await readFile(from)) !== digest(await readFile(to))) throw new Error('copy_verification_failed');
  }
  const manifest = JSON.parse(await readFile(join(source, 'chapter-recovery.json'), 'utf8'));
  const report = { format: 1, recovered_chapters: manifest.picked.map(value => ({ chapter: value.chapter, bytes: value.bytes, lines: value.lines })),
    original_modified: false, tail_preserved: manifest.tail_preserved, latest_approved_revision_proven: false,
    requires_user_review: true, no_text_generated: true, source_variants_preserved_on_server: true };
  await writeFile(join(folder, 'recovery-report.json'), JSON.stringify(report, null, 2), { flag: 'wx', mode: 0o600 });
  await chown(join(folder, 'recovery-report.json'), 1000, 1000);
  console.log(JSON.stringify({ ok: true, directory_in_chat: name, files: files.length + 1, copies_verified: true, original_modified: false }));
} catch {
  console.error('private_recovery_publish_failed');
  process.exitCode = 1;
}
