import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { copyFile, mkdir, mkdtemp, readFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';

const [artifacts, backend, ui] = process.argv.slice(2);
const b = JSON.parse(await readFile(join(backend, 'receipt.json')));
const u = JSON.parse(await readFile(join(ui, 'overlay-manifest.json')));
assert.equal(b.version, '0.2.2-rc.4'); assert.equal(u.target, b.version);
assert.deepEqual(u.managedSettingsOrigins, ['https://ai.neurodock.ru']);
const output = await mkdtemp(join(artifacts, 'rc4-combined-'));
const seen = new Set();
for (const [folder, files, hashKey] of [[join(backend,'overlay'),b.files,'patched'],[join(ui,'OUTPUT'),u.files,'after']]) {
  for (const [name, meta] of Object.entries(files)) {
    assert.match(name, /^@[\w-]+\/[\w-]+\/[\w./-]+$/);
    assert(!name.split('/').includes('..') && !seen.has(name)); seen.add(name);
    const source = join(folder,name), dest = join(output,'overlay',name);
    assert.equal(createHash('sha256').update(await readFile(source)).digest('hex'),meta[hashKey],name);
    await mkdir(dirname(dest),{recursive:true}); await copyFile(source,dest);
  }
}
console.log(output);
