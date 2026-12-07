import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { request } from 'node:http';

const host = 'gateway-fixture:3089';
const sessionId = 'rc4-synthetic-memory-migration';
const snapshot = '/qa/rc4-memory.json';
assert.equal(process.env.HARNESS_UI_TEST_URL, `http://${host}/harness/`);
const seed = process.env.MIGRATION_PHASE === 'seed';
const bootstrap = await fetch(`http://harness-web:3082/session?host=${host}`, {
  headers: { authorization: `Bearer ${'b'.repeat(64)}` }, redirect: 'error',
});
assert.equal(bootstrap.status, 200);
const cookie = (await bootstrap.json()).cookie.split(';')[0];
async function post(method, payload) {
  return new Promise((resolve, reject) => {
    const req = request(`http://harness-web:3080/api/${method}`, {
      method: 'POST', headers: { host, origin: `http://${host}`, cookie, 'content-type': 'application/json' }, signal: AbortSignal.timeout(10000),
    }, async res => {
      try {
        assert.equal(res.statusCode, 200, method);
        let body = ''; res.setEncoding('utf8');
        for await (const chunk of res) body += chunk;
        resolve(JSON.parse(body));
      } catch (err) { reject(err); }
    });
    req.on('error', reject);
    req.end(JSON.stringify(payload));
  });
}
async function memory(action, fields = {}) {
  const result = await post('gateway-chat-memory/manage', { sessionId, action, ...fields });
  assert.equal(result.ok, true, `${action}: ${result.error?.code ?? 'unknown'}`);
  return result.value;
}
if (seed) {
  const method = 'session/create';
  const created = await post(method, { type: 'client-request', rpcId: randomUUID(), method, payload: { args: { request: { sessionId, cwd: '/workspace' } } } });
  assert.equal(created.result.ok, true);
  assert.equal((await memory('list')).records.length, 0);
  const a = (await memory('add', { text: 'Synthetic migration fact A' })).record;
  const b = (await memory('add', { text: 'Synthetic migration fact B' })).record;
  await memory('setStatus', { id: a.id, status: 'critical', expectedStatus: 'normal' });
  await memory('link', { fromId: a.id, toId: b.id, relation: 'supports' });
}
const { records } = await memory('list');
assert.equal(records.length, 2);
const a = records.find(r => r.text === 'Synthetic migration fact A');
assert.equal(a?.status, 'critical');
const { edges } = await memory('graph', { id: a.id });
assert.equal(edges.length, 1);
if (seed) await writeFile(snapshot, JSON.stringify({ records, edges }), { flag: 'wx' });
else assert.deepEqual({ records, edges }, JSON.parse(await readFile(snapshot, 'utf8')));
console.log(seed ? 'Seeded two facts, priority and link.' : 'Verified complete facts and link against baseline.');
