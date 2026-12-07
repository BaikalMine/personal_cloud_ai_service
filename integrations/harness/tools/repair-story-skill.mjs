import { constants } from 'node:fs';
import { chmod, copyFile, lstat, mkdir, readFile, realpath, rename, rm, writeFile } from 'node:fs/promises';
import { createHash, randomUUID } from 'node:crypto';
import { createRequire } from 'node:module';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const { parse } = createRequire('/opt/harness/package.json')('yaml');
const hash = bytes => createHash('sha256').update(bytes).digest('hex');

export async function repairStorySkill(home) {
  if (!home || !home.startsWith('/')) throw new Error('Expected an absolute Harness data directory');
  const root = await realpath(resolve(home)), skillDir = join(root, 'skills', 'story-writing'), path = join(skillDir, 'SKILL.md');
  if ((await lstat(join(root, 'skills'))).isSymbolicLink() || (await lstat(skillDir)).isSymbolicLink() || (await lstat(path)).isSymbolicLink()) throw new Error('Skill path must not contain symbolic links');
  const stat = await lstat(path);
  if (!stat.isFile() || await realpath(dirname(path)) !== skillDir) throw new Error('Unexpected skill path');
  const original = await readFile(path), text = new TextDecoder('utf-8', { fatal:true }).decode(original);
  const match = text.match(/^---(\r?\n)([\s\S]*?)\1---(?:\1|$)/);
  if (!match) throw new Error('Skill frontmatter is missing or malformed');
  try {
    const metadata = parse(match[2]);
    if (metadata?.name !== 'story-writing' || typeof metadata.description !== 'string' || !metadata.description.trim()) throw new Error('Unexpected valid skill metadata');
    return { changed:false };
  } catch (error) {
    if (error.message === 'Unexpected valid skill metadata') throw error;
  }
  const lines = match[2].split(match[1]);
  const candidates = lines.map((line,index) => ({ line,index })).filter(item => /^description:[ \t]+\S/.test(item.line));
  if (candidates.length !== 1) throw new Error('Cannot safely identify a single-line description');
  const { line,index } = candidates[0], value = line.replace(/^description:[ \t]+/, '').trimEnd();
  if (/^["'|>]/.test(value) || !value.includes(': ')) throw new Error('Description is not the supported unquoted YAML case');
  lines[index] = 'description: ' + JSON.stringify(value);
  const metadata = parse(lines.join(match[1]));
  if (metadata?.name !== 'story-writing' || metadata.description !== value) throw new Error('Repaired metadata did not validate');
  const updated = Buffer.from('---' + match[1] + lines.join(match[1]) + match[1] + '---' + text.slice(match[0].length - (match[0].endsWith(match[1]) ? match[1].length : 0)), 'utf8');
  const backups = join(root, 'backups'), backupDir = join(backups, 'skill-metadata');
  for (const directory of [backups, backupDir]) {
    try { await mkdir(directory, { mode:0o700 }); } catch (error) { if (error.code !== 'EEXIST') throw error; }
    if ((await lstat(directory)).isSymbolicLink() || await realpath(directory) !== directory) throw new Error('Backup path must not contain symbolic links');
  }
  const backup = join(backupDir, 'story-writing-' + randomUUID() + '.md');
  await copyFile(path, backup, constants.COPYFILE_EXCL);
  await chmod(backup, 0o600);
  const temporary = join(skillDir, '.skill-metadata-' + randomUUID() + '.tmp');
  try {
    await writeFile(temporary, updated, { flag:'wx', mode:stat.mode & 0o777 });
    if (hash(await readFile(path)) !== hash(original)) throw new Error('Skill changed during repair; original was preserved');
    await rename(temporary, path);
  } finally { await rm(temporary, { force:true }); }
  return { changed:true, backup };
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  console.log(JSON.stringify(await repairStorySkill(process.env.DSH_HOME)));
}
