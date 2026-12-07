import assert from 'node:assert/strict';
import test from 'node:test';
import { isManagedSettingsPage, parseManagedOrigins, patchManagedSettings } from '../ui/managed-settings.mjs';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { tmpdir } from 'node:os';

test('remote settings are confined to the configured HTTPS origin and mount', () => {
  const allowed = parseManagedOrigins('https://ai.neurodock.ru');
  assert.equal(isManagedSettingsPage(new URL('https://ai.neurodock.ru/harness/'), allowed), true);
  for (const url of ['http://ai.neurodock.ru/harness/', 'https://ai.neurodock.ru:444/harness/',
    'https://evil.example/harness/', 'https://ai.neurodock.ru.evil.example/harness/',
    'https://ai.neurodock.ru/', 'https://ai.neurodock.ru/harness-other/']) {
    assert.equal(isManagedSettingsPage(new URL(url), allowed), false, url);
  }
  assert.equal(isManagedSettingsPage(undefined, allowed), false);
  assert.equal(isManagedSettingsPage(new URL('https://ai.neurodock.ru/harness/'), []), false);
});

test('no wildcard, HTTP, credentials, or path is accepted as a managed origin', () => {
  assert.deepEqual(parseManagedOrigins(), []);
  for (const value of ['http://ai.neurodock.ru', 'https://*.neurodock.ru',
    'https://admin:password@ai.neurodock.ru', 'https://ai.neurodock.ru/harness/', 'https://ai.neurodock.ru/']) {
    assert.throws(() => parseManagedOrigins(value), undefined, value);
  }
});

test('unknown settings implementation fails closed and legacy policy remains exact', async t => {
  const dir = await mkdtemp(join(tmpdir(), 'harness-settings-'));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const file = join(dir, 'client.js');
  await writeFile(file, 'unknown implementation');
  await assert.rejects(patchManagedSettings(file, 'https://ai.neurodock.ru'), /Unsupported upstream/);
  await writeFile(file, 'const persistence = ctx.remote.$host.isLoopback ? "host" : "memory";');
  await patchManagedSettings(file, 'https://ai.neurodock.ru');
  assert.match(await readFile(file, 'utf8'), /https:\/\/ai\.neurodock\.ru/);
});

test('verified rc.5 settings are left unchanged and modified source is rejected', async t => {
  const installed = process.env.HARNESS_SETTINGS_CLIENT_PATH;
  if (!installed) return t.skip('requires installed rc.5 settings');
  const dir = await mkdtemp(join(tmpdir(), 'harness-settings-'));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const file = join(dir, 'client.js'), source = await readFile(installed, 'utf8');
  await writeFile(file, source);
  await patchManagedSettings(file, 'https://ai.neurodock.ru');
  assert.equal(await readFile(file, 'utf8'), source);
  await writeFile(file, `${source}\n// modified`);
  await assert.rejects(patchManagedSettings(file, 'https://ai.neurodock.ru'), /Unsupported upstream/);
});
