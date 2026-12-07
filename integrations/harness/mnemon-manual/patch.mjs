import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';

const root = '/opt/mnemon-plugins/node_modules/dsh-mnemon';
const version = async path => JSON.parse(await readFile(path + '/package.json', 'utf8')).version;
assert.equal(await version(root), '0.5.40');
assert.equal(await version('/opt/harness/node_modules/@deepseek-ai/dsh'), '0.2.2-rc.4');
const original = await readFile(root + '/lib/index.js', 'utf8');
assert.equal(createHash('sha256').update(original).digest('hex'),
  'a6d0c79adb1c86501de30032c78969229e62fb344b059006ddbe6995d49c7a51',
  'Unexpected Mnemon bundle; re-audit the snapshot hook before packaging');
const call = 'const snapshot = this.memorySnapshotMessage();';
assert.equal(original.split(call).length, 2);
await writeFile('/tmp/mnemon-manual.js', original.replace(call, 'const snapshot = void 0;'), { flag: 'wx' });
