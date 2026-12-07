import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile, access } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { executeLargeBash } from './large-bash-transport.mjs';

test('large command uses a private file and preserves stdin without putting text in argv', async () => {
  const source = '# synthetic command content\n'.repeat(10000), spec = { command: source, stdin: 'independent input' };
  let argv, path, finish;
  const done = new Promise(resolve => { finish = resolve; });
  const executor = { async executeArgv(received, prepare) {
    assert.equal(received, spec);
    argv = await prepare(new AbortController().signal); path = argv.at(-1);
    assert.equal((await readFile(path)).length, Buffer.byteLength(source));
    return { done };
  } };
  const process = await executeLargeBash(executor, spec);
  assert.equal(process.done, done);
  assert.ok(argv.every(value => Buffer.byteLength(value) < 1000));
  assert.ok(!argv.some(value => value.includes('synthetic command content')));
  finish();
  for (let index = 0; index < 30; index++) { try { await access(path); await delay(10); } catch { break; } }
  await assert.rejects(access(path));
});
