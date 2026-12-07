// Explicit rc.4 fixture; run with the staged overlay loader.
import assert from 'node:assert/strict';
import { mkdir, mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { WorkspaceRegistry } from '@deepseek-ai/dsh-workspace';
import { SessionProjectionCache } from '@deepseek-ai/dsh-session-projection-cache';
import YAML from 'yaml';

test('archive deletion rejects unarchive before state access for live and staged deletions', async t => {
  const previous = process.env.DSH_HOME;
  const home = await mkdtemp(join(tmpdir(), 'archive-rc4-'));
  const symbol = Symbol.for('ai-gateway.archiveDeleting');
  const prior = globalThis[symbol];
  t.after(async () => {
    if (prior === undefined) delete globalThis[symbol]; else globalThis[symbol] = prior;
    if (previous === undefined) delete process.env.DSH_HOME; else process.env.DSH_HOME = previous;
    await rm(home, {recursive:true,force:true});
  });
  process.env.DSH_HOME = home;
  globalThis[symbol] = new Set(['synthetic-live']);
  await mkdir(join(home,'archive-delete','synthetic-staged'), {recursive:true});
  const registry = {enqueueOperation:run=>run(), requireState:()=>({archivedSessionIds:[]})};
  for (const id of ['synthetic-live','synthetic-staged']) {
    await assert.rejects(WorkspaceRegistry.prototype.unarchiveSession.call(registry,id),/deletion is in progress/);
  }
  await WorkspaceRegistry.prototype.unarchiveSession.call(registry,'unrelated');
  await SessionProjectionCache.prototype.put.call({},'synthetic-live',null,null);
});

for (const preset of ['standard','ptc','cordis']) test(`rc.4 ${preset} preset changes only the five compaction defaults`, async () => {
  const name = `@deepseek-ai/dsh-web-app/presets/${preset}.patch.yml`;
  const parse = async path => YAML.parseDocument(await readFile(path,'utf8'),{logLevel:'silent'}).toJS();
  const original = await parse(new URL('../../../../artifacts/harness-022-rc4-candidate/node_modules/'+name,import.meta.url));
  const patched = await parse(join(process.env.HARNESS_BACKEND_STAGE,'overlay',name));
  let found = 0;
  function removeDefaults(node) {
    if (!node || typeof node !== 'object') return;
    if (node.id === 'compaction-basic' && node.name === '@deepseek-ai/dsh-compaction-basic') {
      assert.deepEqual(node.config,{auto:true,thresholdRatio:.8,headroomTokens:8192,retainTokens:16384,maxTokens:8192});
      delete node.config;
      found++;
    }
    for (const child of Object.values(node)) removeDefaults(child);
  }
  removeDefaults(patched);
  assert.equal(found,1);
  assert.deepEqual(patched,original);
});
