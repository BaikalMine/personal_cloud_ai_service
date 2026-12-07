// Run against an immutable application image, never against chat volumes.
import { readdir, readFile, readlink } from 'node:fs/promises';
import { createHash } from 'node:crypto';
import { join } from 'node:path';

const root = '/opt/harness/node_modules';
const result = {};
async function scan(dir) {
  for (const item of await readdir(join(root, dir), { withFileTypes: true })) {
    const key = dir ? `${dir}/${item.name}` : item.name;
    if (item.isDirectory()) await scan(key);
    else if (item.isSymbolicLink()) result[key] = `link:${await readlink(join(root, key))}`;
    else if (item.isFile()) result[key] = createHash('sha256').update(await readFile(join(root, key))).digest('hex');
  }
}
await scan('');
console.log(JSON.stringify(result));
