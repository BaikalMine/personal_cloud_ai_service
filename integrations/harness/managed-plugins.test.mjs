import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, readlink, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { installManagedPlugins } from './managed-plugins.mjs';

test('managed plugins preserve existing profile and are idempotent', async t => {
  const root = await mkdtemp(join(tmpdir(), 'managed-plugins-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const profile = join(root, 'profile'), source = join(root, 'packages');
  for (const name of ['dsh-context', '@michengai/dsh-skills-manager']) {
    await mkdir(join(source, name), { recursive: true });
    await writeFile(join(source, name, 'package.json'), '{}');
  }
  await mkdir(profile);
  await writeFile(join(profile, 'package.json'), JSON.stringify({ dependencies: { custom: '1' }, dsh: { profile: { bundles: ['custom'] } }, other: true }));
  await installManagedPlugins(profile, source);
  const before = await readFile(join(profile, 'package.json'), 'utf8');
  await installManagedPlugins(profile, source);
  assert.equal(await readFile(join(profile, 'package.json'), 'utf8'), before);
  const manifest = JSON.parse(before);
  assert.equal(manifest.other, true); assert.equal(manifest.dependencies.custom, '1');
  assert.deepEqual(manifest.dsh.profile.bundles, ['custom', 'dsh-context', '@michengai/dsh-skills-manager']);
  assert.equal(await readlink(join(profile, 'node_modules/dsh-context')), join(source, 'dsh-context'));
});

test('managed plugins refuse to replace an existing user package', async t => {
  const root = await mkdtemp(join(tmpdir(), 'managed-plugins-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const profile = join(root, 'profile'); await mkdir(profile);
  const original = JSON.stringify({ dependencies: { 'dsh-context': '^0.1.0' }, dsh: { profile: { bundles: [] } } });
  await writeFile(join(profile, 'package.json'), original);
  await assert.rejects(installManagedPlugins(profile, join(root, 'packages')), /Existing plugin conflict/);
  assert.equal(await readFile(join(profile, 'package.json'), 'utf8'), original);
});
