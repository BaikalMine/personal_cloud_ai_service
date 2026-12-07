import assert from 'node:assert/strict';
import test from 'node:test';
import { callReaTool, REA_CALL_TIMEOUT_MS } from './rea-call.mjs';

test('REA passes timeout and cancellation in the installed two-argument MCP API', async () => {
  const controller = new AbortController();
  const args = { limit: 5 };
  const expected = { content: [] };
  let calls = 0;
  const client = { async callTool(...input) {
    calls++;
    assert.equal(input.length, 2);
    assert.deepEqual(input[0], { name: 'binary_session', arguments: args });
    assert.equal(input[1].timeout, REA_CALL_TIMEOUT_MS);
    assert.ok(input[1].timeout > 330000);
    assert.equal(input[1].signal, controller.signal);
    return expected;
  } };
  assert.equal(await callReaTool(client, 'binary_session', args, controller.signal), expected);
  assert.equal(calls, 1);
});

test('REA does not replay timed-out calls or hide backend errors', async () => {
  const failure = new Error('Request timed out');
  let calls = 0;
  const client = { async callTool() { calls++; throw failure; } };
  await assert.rejects(callReaTool(client, 'binary_session', {}, undefined), error => error === failure);
  assert.equal(calls, 1);
});
