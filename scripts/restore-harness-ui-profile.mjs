import { readFile, readlink, rename, unlink, writeFile } from 'node:fs/promises';

const manifest = '/data/dsh/profiles/web/package.json';
const link = '/data/dsh/profiles/web/node_modules/@ai-gateway/harness-ui';
const expected = '/opt/harness/node_modules/@ai-gateway/harness-ui';
const original = await readFile('/restore/package.json');
JSON.parse(original.toString('utf8'));
let target;
try { target = await readlink(link); }
catch (error) { if (error.code !== 'ENOENT') throw error; }
if (target && target !== expected) throw new Error('Refusing to remove another profile dependency');
const temporary = `${manifest}.restore-${process.pid}.tmp`;
await writeFile(temporary, original, { flag: 'wx', mode: 0o600 });
await rename(temporary, manifest);
if (target === expected) await unlink(link);
console.log('Harness profile manifest restored; image-owned addon link removed.');
