import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, readFile, mkdir, symlink, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { prepareMnemon } from './mnemon-policy.mjs';

test('memory profiles stay separate, private and idempotent', async t => {
  const root=await mkdtemp(join(tmpdir(),'mnemon-policy-'));
  t.after(()=>rm(root,{recursive:true,force:true}));
  const first=join(root,'first'),second=join(root,'second');
  await prepareMnemon(first); const a=process.env.MNEMON_DATA_DIR;
  await prepareMnemon(first);
  const manifest=JSON.parse(await readFile(join(first,'profiles/web/package.json'),'utf8'));
  assert.equal(manifest.dsh.profile.bundles.filter(x=>x==='dsh-mnemon').length,1);
  await prepareMnemon(second); assert.notEqual(process.env.MNEMON_DATA_DIR,a);
  const actual=await import('node:fs/promises');
  assert.equal((await actual.stat(a)).mode & 0o777,0o700);
  await assert.rejects(prepareMnemon('relative'));
  const bad=join(root,'bad');await mkdir(bad);await symlink(a,join(bad,'mnemon'),'dir');
  await assert.rejects(prepareMnemon(bad),/symlink/);
});
