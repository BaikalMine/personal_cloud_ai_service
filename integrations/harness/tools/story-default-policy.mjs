import assert from 'node:assert/strict';
import { createHash, randomUUID } from 'node:crypto';
import { lstat, readFile, realpath, rename, unlink, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';

const require = createRequire('/opt/harness/package.json');
const yaml = require('yaml');
const legacy = 'story-writing', current = 'story-writing-v2';
const legacyPath = '/data/dsh/skills/story-writing/SKILL.md';
const sha = value => createHash('sha256').update(value).digest('hex');
const decoder = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true });

async function regular(path) {
  const stat = await lstat(path);
  assert(stat.isFile() && stat.nlink === 1 && await realpath(path) === path, 'Unexpected redirected skill file');
  return stat;
}

async function setPolicy(path, name, modelInvocable) {
  await regular(path);
  const source = decoder.decode(await readFile(path));
  const head = source.match(/^---(\r?\n)([\s\S]*?)(\r?\n)---(\r?\n)/u);
  assert(head, 'Invalid skill frontmatter delimiter');
  const original = yaml.parseDocument(head[2]);
  assert.equal(original.errors.length, 0);
  assert.equal(original.get('name'), name);
  assert.equal(original.get('disable-model-invocation') === true, modelInvocable, 'Prior invocation policy differs');
  assert.notEqual(original.get('user-invocable'), false, 'Manual skill selection was disabled');
  original.set('disable-model-invocation', !modelInvocable);
  if (name === current) {
    original.set('description', 'Основной навык написания, продолжения, планирования и редактуры художественной прозы: рассказы, сцены, главы, романы и литературная редактура.');
  }
  const body = source.slice(head[0].length);
  const frontmatter = original.toString().trimEnd().replace(/\n/gu, head[1]);
  const result = '---' + head[1] + frontmatter + head[3] + '---' + head[4] + body;
  assert.equal(result.slice(result.match(/^---\r?\n[\s\S]*?\r?\n---\r?\n/u)[0].length), body);
  await writeFile(path, result, 'utf8');
  return { name, bodySHA256: sha(body), modelInvocable, userInvocable: true, sha256: sha(result) };
}

const [action] = process.argv.slice(2);
if (action === 'prepare') {
  const old = await setPolicy('/release/legacy-candidate/SKILL.md', legacy, false);
  const v2 = await setPolicy('/release/story-writing-v2/SKILL.md', current, true);
  console.log(JSON.stringify({ old, v2 }));
} else if (action === 'install-legacy-policy' || action === 'restore-legacy-policy') {
  const [, expected] = process.argv.slice(2);
  assert.match(expected, /^[a-f0-9]{64}$/u);
  const input = action === 'install-legacy-policy' ? '/release/legacy-candidate/SKILL.md' : '/release/legacy-original/SKILL.md';
  const currentStat = await regular(legacyPath);
  assert.equal(sha(await readFile(legacyPath)), expected, 'Live skill was edited concurrently');
  await regular(input);
  const tmp = legacyPath + '.' + randomUUID() + '.tmp';
  try {
    await writeFile(tmp, await readFile(input), { flag: 'wx', mode: currentStat.mode & 0o777 });
    await rename(tmp, legacyPath);
  } finally { await unlink(tmp).catch(error => { if (error.code !== 'ENOENT') throw error; }); }
} else if (action === 'check') {
  const { FileSystemSkillProvider } = await import('/opt/harness/node_modules/@deepseek-ai/dsh-skill-filesystem/lib/index.js');
  const signal = new AbortController().signal;
  const warnings = [];
  const provider = new FileSystemSkillProvider({ get() {}, logger: { warn: message => warnings.push(message) } },
    { invalidate() {}, signal }, { watch: false });
  try {
    const observed = await provider.list({ cwd: '/workspace' });
    const list = Array.isArray(observed) ? observed : observed.candidates;
    const result = {};
    for (const [name, auto] of [[legacy, false], [current, true]]) {
      const entries = list.filter(entry => entry.name === name);
      assert.equal(entries.length, 1, 'Expected one active skill definition for ' + name);
      const skill = await provider.get(entries[0], { signal });
      assert.equal(skill.invocation.modelInvocable, auto);
      assert.equal(skill.invocation.userInvocable, true);
      result[name] = { modelInvocable: auto, userInvocable: true, sha256: sha(await readFile(entries[0].path)), path: entries[0].path };
    }
    assert(!warnings.some(message => String(message).includes('story-writing')));
    console.log(JSON.stringify(result));
  } finally { await provider.dispose(); }
} else {
  throw new Error('Unsupported Story Writing policy operation');
}
