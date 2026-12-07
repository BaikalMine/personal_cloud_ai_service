import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, writeFile, readFile, readdir, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { rehashFrontend } from './rehash-frontend-assets.mjs';

test('entry, self references, HTML and dependent chunks get one stable cache key', async t => {
  const root = await mkdtemp(join(tmpdir(), 'harness-fingerprint-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  await mkdir(join(root, 'assets'));
  await writeFile(join(root, 'index.html'), '<script src="/assets/index-old.js"></script>');
  await writeFile(join(root, 'assets/index-old.js'), 'const self="index-old.js"; const value=1;');
  await writeFile(join(root, 'assets/chunk.js'), 'import "./index-old.js";');
  await writeFile(join(root, 'manifest.webmanifest'), '{"name":"Harness"}');
  const result = await rehashFrontend(root);
  assert.equal(result.changed, true);
  for (const path of ['index.html', 'assets/chunk.js', `assets/${result.name}`]) {
    const source = await readFile(join(root, path), 'utf8');
    assert.ok(source.includes(result.name));
    assert.ok(!source.includes('index-old.js'));
  }
  assert.ok(!(await readdir(join(root, 'assets'))).includes('index-old.js'));
  assert.deepEqual(await rehashFrontend(root), { name: result.name, changed: false });
  await writeFile(join(root, 'assets', result.name), (await readFile(join(root, 'assets', result.name), 'utf8')).replace('value=1', 'value=2'));
  const second = await rehashFrontend(root);
  assert.notEqual(second.name, result.name);
  assert.ok((await readFile(join(root, 'assets/chunk.js'), 'utf8')).includes(second.name));
});

test('ambiguous entries fail before writes', async t => {
  const root = await mkdtemp(join(tmpdir(), 'harness-fingerprint-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  await mkdir(join(root, 'assets'));
  await writeFile(join(root, 'assets/index-one.js'), 'one');
  await writeFile(join(root, 'assets/index-two.js'), 'two');
  await assert.rejects(rehashFrontend(root), /Ambiguous/);
  assert.equal(await readFile(join(root, 'assets/index-one.js'), 'utf8'), 'one');
});
