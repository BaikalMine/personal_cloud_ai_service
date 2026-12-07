const test = require('node:test');
const assert = require('node:assert/strict');
const { mkdtemp, mkdir, writeFile, rm } = require('node:fs/promises');
const { execFile } = require('node:child_process');
const { promisify } = require('node:util');
const { tmpdir } = require('node:os');
const { join } = require('node:path');
const exec = promisify(execFile);

test('checks effective native fallback and rejects missing or incompatible placeholders', async t => {
  const dir = await mkdtemp(join(tmpdir(), 'locale-audit-'));
  t.after(() => rm(dir, {recursive:true, force:true}));
  const ui = join(dir, 'ui'), en = join(dir, 'en.json'), ru = join(dir, 'native.json');
  await mkdir(ui);
  await writeFile(en, JSON.stringify({sample:{a:'Hello {name}',b:'Other'}}));
  await writeFile(ru, JSON.stringify({sample:{a:'Привет {name}',b:'Другое'}}));
  const local = join(ui, 'ru-test.json');
  await writeFile(local, JSON.stringify({sample:{a:'Здравствуйте {name}'}}));
  const run = () => exec(process.execPath, [join(__dirname, 'audit-locales-022.cjs'), en, ui, ru]);
  let result = JSON.parse((await run()).stdout);
  assert.deepEqual(result.missing, []);
  assert.equal(result.nativeFallbackCount, 1);
  await writeFile(local, JSON.stringify({sample:{a:'Здравствуйте {wrong}'}}));
  await assert.rejects(run(), error => JSON.parse(error.stdout).placeholders[0].key === 'sample.a');
  await writeFile(local, '{}');
  await writeFile(ru, '{}');
  await assert.rejects(run(), error => JSON.parse(error.stdout).missing.length === 2);
});
