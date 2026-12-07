import assert from 'node:assert/strict';
import { chmod, cp, link, lstat, mkdir, mkdtemp, readFile, readdir, rename, rm, symlink, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { FileSystemSkillProvider } from '/opt/harness/node_modules/@deepseek-ai/dsh-skill-filesystem/lib/index.js';
import { bundleFiles, installStorySkill, replaceStorySkill } from './install-story-skill.mjs';

const source = process.env.STORY_SKILL_SOURCE;
assert.ok(source, 'Set STORY_SKILL_SOURCE to the candidate bundle');

async function fixture(run) {
  const directory = await mkdtemp(join(tmpdir(), 'story-skill-test-'));
  try { await run(directory); }
  finally { await rm(directory, { recursive: true, force: true }); }
}

test('entrypoint and long-form instructions require consent and allow a memory-free fallback', async () => {
  for (const name of ['SKILL.md', 'references/long-form.md']) {
    const text = await readFile(join(source, name), 'utf8');
    assert.match(text, /только после отдельного явного согласия пользователя на чтение/);
    assert.match(text, /только после отдельного явного согласия на запись/);
    assert.match(text, /Запрос написать или продолжить историю сам по себе не является таким согласием/);
    assert.match(text, /не обращаться к памяти, включая проверку её содержимого или доступности/);
    assert.match(text, /Если согласия нет или хранилище недоступно, использовать только предоставленный пользователем контекст и не откладывать завершение главы из-за памяти/);
    assert.doesNotMatch(text, /обязательно обновить память|память не обновлена — глава ещё не закончена/);
  }
  const longForm = await readFile(join(source, 'references/long-form.md'), 'utf8');
  assert.match(longForm, /Обновление памяти не является условием завершения главы/);
});

test('installed Harness provider discovers and loads the complete skill and resources', async () => {
  await fixture(async home => {
    const installed = await installStorySkill(source, home);
    assert.equal(installed.unchanged, false);
    const warnings = [];
    const provider = new FileSystemSkillProvider({ get() {}, logger: { warn: message => warnings.push(message) } },
      { invalidate() {}, signal: new AbortController().signal },
      { includeDefaultRoots: false, customSkillDirs: [join(home, 'skills')], watch: false });
    try {
      const observation = await provider.list({ cwd: '/workspace' });
      const catalog = Array.isArray(observation) ? observation : observation.candidates;
      assert.equal(catalog.length, 1);
      const candidate = catalog[0];
      assert.equal(candidate.name, 'story-writing');
      const loaded = await provider.get(candidate, { signal: new AbortController().signal });
      assert.equal(loaded.invocation.modelInvocable, true);
      assert.equal(loaded.invocation.userInvocable, true);
      assert.equal(loaded.resourceBase.path, join(home, 'skills/story-writing'));
      assert.ok(loaded.content.length > 3000);
      for (const name of bundleFiles.slice(1)) {
        const current = await readFile(join(loaded.resourceBase.path, name));
        assert.deepEqual(current, await readFile(join(source, name)));
      }
      assert.deepEqual(warnings, []);
    } finally { await provider.dispose(); }
    assert.equal((await installStorySkill(source, home)).unchanged, true);
  });
});

test('a broken reference is rejected before installing anything', async () => {
  await fixture(async directory => {
    const bundle = join(directory, 'source');
    await cp(source, bundle, { recursive: true });
    await rm(join(bundle, 'references/revision.md'));
    await assert.rejects(installStorySkill(bundle, join(directory, 'home')), /missing skill resources/);
    await assert.rejects(readFile(join(directory, 'home/skills/story-writing/SKILL.md')), { code: 'ENOENT' });
  });
});

test('different user-authored instructions are preserved rather than replaced', async () => {
  await fixture(async home => {
    await installStorySkill(source, home);
    const entry = join(home, 'skills/story-writing/SKILL.md');
    const edited = `${await readFile(entry, 'utf8')}\nUser-authored additional instruction.\n`;
    await writeFile(entry, edited);
    await assert.rejects(installStorySkill(source, home), /Existing story-writing skill differs/);
    assert.equal(await readFile(entry, 'utf8'), edited);
  });
});

test('an invalid user-authored skill is preserved without requiring valid YAML', async () => {
  await fixture(async home => {
    await installStorySkill(source, home);
    const entry = join(home, 'skills/story-writing/SKILL.md');
    const edited = '---\nname: story-writing\ndescription: invalid: YAML\n---\nPersonal content.\n';
    await writeFile(entry, edited);
    await assert.rejects(installStorySkill(source, home), /Existing story-writing skill differs or is invalid/);
    assert.equal(await readFile(entry, 'utf8'), edited);
  });
});

test('an existing older bundle is preserved when a new resource is absent', async () => {
  await fixture(async home => {
    await installStorySkill(source, home);
    const entry = join(home, 'skills/story-writing/SKILL.md');
    const before = await readFile(entry);
    await rm(join(home, 'skills/story-writing/references/erotic-writing.md'));
    await assert.rejects(installStorySkill(source, home), /Existing story-writing skill differs or is invalid/);
    assert.deepEqual(await readFile(entry), before);
    await assert.rejects(readFile(join(home, 'skills/story-writing/references/erotic-writing.md')), { code: 'ENOENT' });
  });
});

test('invalid candidate YAML is rejected before installation', async () => {
  await fixture(async directory => {
    const bundle = join(directory, 'source');
    await cp(source, bundle, { recursive: true });
    const entry = join(bundle, 'SKILL.md');
    const contents = await readFile(entry, 'utf8');
    await writeFile(entry, contents.replace(/description: '([^\n]+)'/, 'description: $1'));
    await assert.rejects(installStorySkill(bundle, join(directory, 'home')));
    await assert.rejects(readFile(join(directory, 'home/skills/story-writing/SKILL.md')), { code: 'ENOENT' });
  });
});

test('an undiscoverable resource is rejected', async () => {
  await fixture(async directory => {
    const bundle = join(directory, 'source');
    await cp(source, bundle, { recursive: true });
    const entry = join(bundle, 'SKILL.md');
    const contents = await readFile(entry, 'utf8');
    await writeFile(entry, contents.replaceAll('references/erotic-writing.md', 'references/missing.md'));
    await assert.rejects(installStorySkill(bundle, join(directory, 'home')), /Broken or undiscoverable references/);
  });
});

async function userSkill(home) {
  const target = join(home, 'skills/story-writing');
  await mkdir(join(target, '.private', 'empty'), { recursive: true });
  await writeFile(join(target, 'SKILL.md'), '---\ndescription: invalid: YAML\n---\nCustom skill.\n');
  await writeFile(join(target, '.private', 'notes.bin'), Buffer.from([0, 1, 255, 17]));
  await chmod(join(target, '.private', 'notes.bin'), 0o640);
  return target;
}

test('replacement requires separate authorization and quiescence', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    const before = await readFile(join(target, 'SKILL.md'));
    await assert.rejects(replaceStorySkill(source, home), /authorization/);
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true }), /stopped/);
    await assert.rejects(installStorySkill(source, home), /Existing story-writing skill differs or is invalid/);
    assert.deepEqual(await readFile(join(target, 'SKILL.md')), before);
    await assert.rejects(lstat(join(home, '.story-writing-backups')), { code: 'ENOENT' });
  });
});

test('explicit replacement verifies and retains a complete independent backup and original', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    const oldEntry = await readFile(join(target, 'SKILL.md'));
    const oldExtra = await readFile(join(target, '.private', 'notes.bin'));
    const result = await replaceStorySkill(source, home, { confirmed: true, quiesced: true });
    assert.deepEqual(await readFile(join(target, 'SKILL.md')), await readFile(join(source, 'SKILL.md')));
    for (const saved of [result.backup, result.original]) {
      assert.deepEqual(await readFile(join(saved, 'SKILL.md')), oldEntry);
      assert.deepEqual(await readFile(join(saved, '.private', 'notes.bin')), oldExtra);
      assert.equal((await lstat(join(saved, '.private', 'notes.bin'))).mode & 0o777, 0o640);
      assert.deepEqual(await readdir(join(saved, '.private', 'empty')), []);
    }
    await writeFile(join(result.original, 'SKILL.md'), 'changed original');
    assert.deepEqual(await readFile(join(result.backup, 'SKILL.md')), oldEntry);
  });
});

test('a failed replacement restores the exact original and retains its backup', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    const oldEntry = await readFile(join(target, 'SKILL.md'));
    const oldExtra = await readFile(join(target, '.private', 'notes.bin'));
    let calls = 0;
    const failCandidateRename = async (from, to) => {
      if (++calls === 2) throw new Error('synthetic install failure');
      return rename(from, to);
    };
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true, renamePath: failCandidateRename }), /preserved or restored/);
    assert.deepEqual(await readFile(join(target, 'SKILL.md')), oldEntry);
    assert.deepEqual(await readFile(join(target, '.private', 'notes.bin')), oldExtra);
    const [transaction] = await readdir(join(home, '.story-writing-backups'));
    assert.deepEqual(await readFile(join(home, '.story-writing-backups', transaction, 'backup', '.private', 'notes.bin')), oldExtra);
  });
});

test('a failed backup leaves the existing skill untouched', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    const oldEntry = await readFile(join(target, 'SKILL.md'));
    const failCopy = async () => { throw new Error('synthetic backup failure'); };
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true, copyTree: failCopy }), /preserved or restored/);
    assert.deepEqual(await readFile(join(target, 'SKILL.md')), oldEntry);
    assert.deepEqual(await readFile(join(target, '.private', 'notes.bin')), Buffer.from([0, 1, 255, 17]));
  });
});

test('a corrupted backup is rejected before the existing skill is moved', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    const oldEntry = await readFile(join(target, 'SKILL.md'));
    const corruptCopy = async (from, to, options) => {
      await cp(from, to, options);
      await writeFile(join(to, '.private', 'notes.bin'), 'corrupted backup');
    };
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true, copyTree: corruptCopy }), /preserved or restored/);
    assert.deepEqual(await readFile(join(target, 'SKILL.md')), oldEntry);
    assert.deepEqual(await readFile(join(target, '.private', 'notes.bin')), Buffer.from([0, 1, 255, 17]));
  });
});

test('rollback failure retains both the verified backup and original for manual recovery', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    const oldEntry = await readFile(join(target, 'SKILL.md'));
    let calls = 0;
    const failInstallAndRollback = async (from, to) => {
      if (++calls >= 2) throw new Error('synthetic rename failure');
      return rename(from, to);
    };
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true, renamePath: failInstallAndRollback }), /rollback failed/);
    const [transaction] = await readdir(join(home, '.story-writing-backups'));
    const saved = join(home, '.story-writing-backups', transaction);
    for (const name of ['backup', 'original']) assert.deepEqual(await readFile(join(saved, name, 'SKILL.md')), oldEntry);
    await assert.rejects(lstat(target), { code: 'ENOENT' });
  });
});

test('a failed installed-candidate verification restores the original', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    const oldEntry = await readFile(join(target, 'SKILL.md'));
    let calls = 0;
    const corruptInstalledCandidate = async (from, to) => {
      await rename(from, to);
      if (++calls === 2) await writeFile(join(to, 'SKILL.md'), 'invalid candidate');
    };
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true, renamePath: corruptInstalledCandidate }), /preserved or restored/);
    assert.deepEqual(await readFile(join(target, 'SKILL.md')), oldEntry);
    const [transaction] = await readdir(join(home, '.story-writing-backups'));
    assert.deepEqual(await readFile(join(home, '.story-writing-backups', transaction, 'backup', 'SKILL.md')), oldEntry);
  });
});

test('replacement rejects symbolic links in the existing skill and backup root', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    await symlink(join(target, 'SKILL.md'), join(target, '.private', 'link'));
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true }), /Symbolic link/);
    assert.equal((await lstat(join(target, '.private', 'link'))).isSymbolicLink(), true);
    await rm(join(target, '.private', 'link'));
    await symlink(target, join(home, '.story-writing-backups'), 'dir');
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true }), /Not a regular directory/);
    assert.equal((await lstat(join(target, '.private', 'notes.bin'))).isFile(), true);
  });
});

test('replacement rejects hard-linked user files', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    await link(join(target, 'SKILL.md'), join(home, 'external-hardlink'));
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true }), /hard-linked/);
    assert.equal(await readFile(join(target, 'SKILL.md'), 'utf8'), '---\ndescription: invalid: YAML\n---\nCustom skill.\n');
  });
});

test('replacement rejects symbolic links for the candidate or existing skill directory', async () => {
  await fixture(async home => {
    const target = await userSkill(home);
    const sourceLink = join(home, 'source-link');
    await symlink(source, sourceLink, 'dir');
    await assert.rejects(replaceStorySkill(sourceLink, home, { confirmed: true, quiesced: true }), /Not a regular directory/);
    await rename(target, join(home, 'real-skill'));
    await symlink(join(home, 'real-skill'), target, 'dir');
    await assert.rejects(replaceStorySkill(source, home, { confirmed: true, quiesced: true }), /Not a regular directory/);
    assert.equal(await readFile(join(home, 'real-skill', 'SKILL.md'), 'utf8'), '---\ndescription: invalid: YAML\n---\nCustom skill.\n');
  });
});
