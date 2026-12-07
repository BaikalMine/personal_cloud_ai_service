import assert from 'node:assert/strict';
import { createHash, randomUUID } from 'node:crypto';
import { cp, lstat, mkdir, readFile, readdir, realpath, rename, rm, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const require = createRequire('/opt/harness/package.json');
const { parse } = require('yaml');
export const bundleFiles = [
  'SKILL.md', 'references/story-craft.md', 'references/revision.md', 'references/long-form.md',
  'references/erotic-writing.md',
];
const digest = bytes => createHash('sha256').update(bytes).digest('hex');

async function filesIn(directory, prefix = '') {
  const result = [];
  for (const entry of await readdir(directory, { withFileTypes: true })) {
    const name = prefix + entry.name;
    if (entry.isDirectory()) result.push(...await filesIn(join(directory, entry.name), `${name}/`));
    else if (entry.isFile()) result.push(name);
    else throw new Error(`Non-regular skill resource: ${name}`);
  }
  return result.sort();
}

export async function validateBundle(directory) {
  const names = await filesIn(directory);
  const expected = [...bundleFiles, ...(names.includes('references/user-template.md') ? ['references/user-template.md'] : [])];
  assert.deepEqual(names, expected.sort(), 'Unexpected or missing skill resources');
  const files = new Map();
  for (const name of names) {
    const bytes = await readFile(join(directory, name));
    const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    assert.ok(text.trim().length > 100, `Empty skill resource: ${name}`);
    files.set(name, bytes);
  }
  const entry = files.get('SKILL.md').toString('utf8');
  const match = entry.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]+)$/);
  assert.ok(match, 'Missing skill frontmatter');
  const metadata = parse(match[1]);
  assert.equal(metadata.name, 'story-writing');
  assert.equal(typeof metadata.description, 'string');
  assert.ok(metadata.description.length > 20 && metadata.description.length <= 500);
  assert.ok(metadata['disable-model-invocation'] !== true);
  assert.ok(metadata['user-invocable'] !== false);
  const links = [...match[2].matchAll(/\]\((references\/[^)]+)\)|`(references\/[^`]+)`/g)]
    .map(value => value[1] ?? value[2]);
  assert.deepEqual([...new Set(links)].sort(), names.filter(name => name !== 'SKILL.md').sort(), 'Broken or undiscoverable references');
  return files;
}

export async function installStorySkill(source, home) {
  const files = await validateBundle(source);
  const root = join(resolve(home), 'skills');
  const target = join(root, 'story-writing');
  let existing;
  try { existing = await lstat(target); }
  catch (error) { if (error.code !== 'ENOENT') throw error; }
  if (existing) {
    assert.ok(existing.isDirectory() && !existing.isSymbolicLink(), 'Existing skill path is not a regular directory');
    let current;
    try { current = await validateBundle(target); }
    catch (error) {
      throw new Error('Existing story-writing skill differs or is invalid; preserve it and review an update explicitly', { cause: error });
    }
    assert.ok(current.size === files.size && [...files.keys()].every(name => current.has(name) && digest(current.get(name)) === digest(files.get(name))),
      'Existing story-writing skill differs; preserve it and review an update explicitly');
    return { installed: true, unchanged: true, files: files.size };
  }
  await mkdir(root, { recursive: true });
  // Stage outside the watched root so an incomplete bundle is never discovered.
  const staging = join(resolve(home), `.story-writing-stage-${randomUUID()}`);
  await mkdir(staging, { mode: 0o700 });
  try {
    for (const [name, bytes] of files) {
      const path = join(staging, name);
      await mkdir(dirname(path), { recursive: true });
      await writeFile(path, bytes, { mode: 0o600, flag: 'wx' });
    }
    await validateBundle(staging);
    await rename(staging, target);
  } finally {
    await rm(staging, { recursive: true, force: true });
  }
  return { installed: true, unchanged: false, files: files.size };
}

async function regularDirectory(path) {
  const entry = await lstat(path);
  assert.ok(entry.isDirectory() && !entry.isSymbolicLink(), `Not a regular directory: ${path}`);
}

async function snapshotTree(directory, prefix = '', device) {
  const directoryStat = await lstat(directory);
  device ??= directoryStat.dev;
  assert.equal(directoryStat.dev, device, `Filesystem boundary in existing skill: ${prefix || '.'}`);
  const result = prefix ? [] : [{ name: '.', type: 'directory', mode: directoryStat.mode & 0o7777 }];
  const entries = await readdir(directory, { withFileTypes: true });
  for (const entry of entries.sort((a, b) => a.name.localeCompare(b.name))) {
    const path = join(directory, entry.name);
    const name = prefix + entry.name;
    const stat = await lstat(path);
    assert.ok(!stat.isSymbolicLink(), `Symbolic link in existing skill: ${name}`);
    assert.equal(stat.dev, device, `Filesystem boundary in existing skill: ${name}`);
    if (stat.isDirectory()) {
      result.push({ name, type: 'directory', mode: stat.mode & 0o7777 });
      result.push(...await snapshotTree(path, `${name}/`, device));
    } else {
      assert.ok(stat.isFile() && stat.nlink === 1, `Non-regular or hard-linked skill resource: ${name}`);
      const bytes = await readFile(path);
      result.push({ name, type: 'file', mode: stat.mode & 0o7777, size: bytes.length, digest: digest(bytes) });
    }
  }
  return result;
}

// The caller must stop all readers and writers before entering this procedure.
export async function replaceStorySkill(source, home, { confirmed = false, quiesced = false, renamePath = rename, copyTree = cp } = {}) {
  assert.equal(confirmed, true, 'Explicit replacement authorization is required');
  assert.equal(quiesced, true, 'All skill readers and writers must be stopped');
  await regularDirectory(resolve(source));
  assert.equal(await realpath(resolve(source)), resolve(source), 'Candidate path must not traverse a symbolic link');
  const files = await validateBundle(source);
  const base = resolve(home);
  const root = join(base, 'skills');
  const target = join(root, 'story-writing');
  await regularDirectory(base);
  assert.equal(await realpath(base), base, 'Home path must not traverse a symbolic link');
  await regularDirectory(root);
  await regularDirectory(target);
  const originalSnapshot = await snapshotTree(target);

  const backups = join(base, '.story-writing-backups');
  try { await mkdir(backups, { mode: 0o700 }); }
  catch (error) { if (error.code !== 'EEXIST') throw error; }
  await regularDirectory(backups);
  const backupsStat = await lstat(backups);
  assert.equal(backupsStat.mode & 0o077, 0, 'Backup directory must be private');
  if (process.getuid) assert.equal(backupsStat.uid, process.getuid(), 'Backup directory must be owned by the current user');
  assert.equal(backupsStat.dev, (await lstat(root)).dev, 'Backup and skill parent must be on the same filesystem');
  assert.equal(backupsStat.dev, (await lstat(target)).dev, 'Backup and existing skill must be on the same filesystem');
  const transaction = join(backups, randomUUID());
  await mkdir(transaction, { mode: 0o700 });
  const backup = join(transaction, 'backup');
  const original = join(transaction, 'original');
  const candidate = join(transaction, 'candidate');
  const failedCandidate = join(transaction, 'failed-candidate');
  let originalMoved = false;
  let candidateInstalled = false;
  try {
    await copyTree(target, backup, { recursive: true, errorOnExist: true, force: false, preserveTimestamps: true });
    await regularDirectory(backup);
    assert.deepEqual(await snapshotTree(backup), originalSnapshot, 'Backup verification failed');
    assert.deepEqual(await snapshotTree(target), originalSnapshot, 'Existing skill changed during backup');
    await mkdir(candidate, { mode: 0o700 });
    for (const [name, bytes] of files) {
      const path = join(candidate, name);
      await mkdir(dirname(path), { recursive: true });
      await writeFile(path, bytes, { mode: 0o600, flag: 'wx' });
    }
    const staged = await validateBundle(candidate);
    assert.ok(bundleFiles.every(name => digest(staged.get(name)) === digest(files.get(name))), 'Candidate verification failed');
    assert.deepEqual(await snapshotTree(target), originalSnapshot, 'Existing skill changed before replacement');
    await renamePath(target, original);
    originalMoved = true;
    assert.deepEqual(await snapshotTree(original), originalSnapshot, 'Moved original verification failed');
    await renamePath(candidate, target);
    candidateInstalled = true;
    const installed = await validateBundle(target);
    assert.ok(bundleFiles.every(name => digest(installed.get(name)) === digest(files.get(name))), 'Installed candidate verification failed');
    return { installed: true, unchanged: false, backup, original, files: files.size };
  } catch (error) {
    if (originalMoved) {
      try {
        if (candidateInstalled) await renamePath(target, failedCandidate);
        await renamePath(original, target);
        assert.deepEqual(await snapshotTree(target), originalSnapshot, 'Restored original verification failed');
      } catch (rollbackError) {
        throw new AggregateError([error, rollbackError], `Replacement and rollback failed; preserve ${transaction} and recover the original manually`);
      }
    }
    throw new Error(`Replacement failed; existing skill preserved or restored. Backup transaction: ${transaction}`, { cause: error });
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const [source, ...flags] = process.argv.slice(2);
  assert.ok(source && process.env.DSH_HOME, 'Supply a skill bundle and DSH_HOME');
  if (flags.length === 0) console.log(JSON.stringify(await installStorySkill(source, process.env.DSH_HOME)));
  else {
    assert.deepEqual(flags, ['--replace-existing', '--confirm-quiesced'], 'Explicit replacement and quiescence flags are required');
    console.log(JSON.stringify(await replaceStorySkill(source, process.env.DSH_HOME, { confirmed: true, quiesced: true })));
  }
}
