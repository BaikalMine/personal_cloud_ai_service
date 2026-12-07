import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, rm, symlink, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createRequire } from 'node:module';
import { repairStorySkill } from './repair-story-skill.mjs';
import { FileSystemSkillProvider } from '/opt/harness/node_modules/@deepseek-ai/dsh-skill-filesystem/lib/index.js';

const { parse } = createRequire('/opt/harness/package.json')('yaml');
async function fixture(run) {
  const root = await mkdtemp(join(tmpdir(), 'skill-repair-test-'));
  try { await mkdir(join(root,'skills','story-writing'), {recursive:true}); await run(root,join(root,'skills','story-writing','SKILL.md')); }
  finally { await rm(root,{recursive:true,force:true}); }
}
test('repairs only the malformed description, preserves the body and makes a backup', async () => fixture(async (home,file) => {
  const body = '\n# Synthetic instructions\n\nContent must remain byte-for-byte.\n';
  const original = '---\nname: story-writing\ndescription: Рассказы. Триггеры: написать главу\n---' + body;
  await writeFile(file, original);
  const result = await repairStorySkill(home);
  assert.equal(result.changed,true);
  assert.equal(await readFile(result.backup,'utf8'),original);
  const after = await readFile(file,'utf8');
  assert.equal(after.slice(after.indexOf('\n---\n') + 4),body);
  assert.equal(parse(after.split('---\n')[1]).description,'Рассказы. Триггеры: написать главу');
  assert.deepEqual(await repairStorySkill(home),{changed:false});
}));
test('valid user metadata and instructions are never rewritten', async () => fixture(async (home,file) => {
  const original='---\nname: story-writing\ndescription: "A valid description"\n---\nPersonal instruction.\n';
  await writeFile(file,original);
  assert.deepEqual(await repairStorySkill(home),{changed:false});
  assert.equal(await readFile(file,'utf8'),original);
}));
test('unsupported malformed metadata is rejected unchanged', async () => fixture(async (home,file) => {
  const original='---\nname: story-writing\ndescription: >\n  text\ninvalid: [\n---\nContent.\n';
  await writeFile(file,original);
  await assert.rejects(repairStorySkill(home));
  assert.equal(await readFile(file,'utf8'),original);
}));
test('symbolic links to another skill are rejected', async () => fixture(async (home,file) => {
  await writeFile(join(home,'outside.md'),'---\nname: story-writing\ndescription: ok\n---\n');
  await symlink(join(home,'outside.md'),file);
  await assert.rejects(repairStorySkill(home),/symbolic links/);
}));
test('installed filesystem provider discovers the repaired synthetic skill', async () => fixture(async (home,file) => {
  await writeFile(file,'---\nname: story-writing\ndescription: Описание. Триггеры: рассказ\n---\nSynthetic instructions.\n');
  const provider=new FileSystemSkillProvider({ get() {}, logger:{ warn() {} } }, { invalidate() {}, signal:new AbortController().signal },
    { includeDefaultRoots:false, customSkillDirs:[join(home,'skills')], watch:false });
  try {
    const list=async () => { const result=await provider.list({cwd:'/workspace'}); return Array.isArray(result) ? result : result.candidates; };
    assert.equal((await list()).some(item => item.name === 'story-writing'),false);
    await repairStorySkill(home);
    const candidate=(await list()).find(item => item.name === 'story-writing');
    assert.ok(candidate);
    const skill=await provider.get(candidate,{ signal:new AbortController().signal });
    assert.equal(skill.invocation.userInvocable,true);
    assert.equal(skill.invocation.modelInvocable,true);
  } finally { await provider.dispose(); }
}));
