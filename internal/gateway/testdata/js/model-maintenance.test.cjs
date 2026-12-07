const test = require('node:test'), assert = require('node:assert/strict');
const { create } = require('../../static/model-maintenance.js');
const revision = 'a'.repeat(64);
const first = { revision, total: 25, processed: 20, unconfirmed: 1 };
const last = { revision, total: 25, processed: 25, unconfirmed: 0, updates: 3 };

test('sends only cursors and displays the grouped server count', async () => {
  const calls = [];
  const batch = create({ check: async cursor => { calls.push(cursor); return cursor.offset ? last : first; } });
  batch.start('loras');
  await batch.run();
  assert.deepEqual(calls, [{ kind: 'loras', offset: 0, revision: '' }, { kind: 'loras', offset: 20, revision }]);
  assert.equal(batch.snapshot().unconfirmed, 1);
  assert.equal(batch.snapshot().updates, 3);
  assert.equal(batch.snapshot().status, 'completed');
});

test('failed request pauses without losing its place or retrying automatically', async () => {
  let calls = 0, saved;
  const batch = create({ check: async cursor => {
    calls++;
    if (cursor.offset) throw new Error('rate limited');
    return first;
  }, save: state => saved = state });
  batch.start('loras');
  await batch.run();
  assert.equal(calls, 2);
  assert.equal(saved.processed, 20);
  assert.equal(saved.status, 'paused');
  const resumed = create({ initial: saved, check: async cursor => {
    assert.equal(cursor.offset, 20);
    return last;
  } });
  await resumed.run();
  assert.equal(resumed.snapshot().unconfirmed, 1);
  assert.equal(resumed.snapshot().status, 'completed');
});

test('page departure finishes only the current batch and persists progress', async () => {
  let resolve;
  const batch = create({ check: () => new Promise(r => resolve = r) });
  batch.start('checkpoints');
  const run = batch.run();
  batch.pause();
  resolve(first);
  await run;
  assert.equal(batch.snapshot().status, 'paused');
  assert.equal(batch.snapshot().processed, 20);
  assert.equal(batch.snapshot().canResume, true);
});

test('rejects a malformed response without advancing and accepts an empty catalog', async () => {
  const bad = create({ check: async () => ({ ...first, processed: 0 }) });
  bad.start('loras');
  await bad.run();
  assert.equal(bad.snapshot().processed, 0);
  assert.equal(bad.snapshot().status, 'paused');
  const empty = create({ check: async () => ({ revision, total: 0, processed: 0, unconfirmed: 0, updates: 0 }) });
  empty.start('checkpoints');
  await empty.run();
  assert.equal(empty.snapshot().status, 'completed');
  assert.equal(empty.snapshot().updates, 0);
});
