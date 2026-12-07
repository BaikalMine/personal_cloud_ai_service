import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { request } from 'node:http';
import { networkInterfaces } from 'node:os';

const address = Object.values(networkInterfaces()).flat().find(value => value.family === 'IPv4' && !value.internal).address;
const publicUrl = new URL(process.env.HARNESS_PUBLIC_URL);
async function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: address, port, path, method: body ? 'POST' : 'GET', headers }, res => {
      let text = '';
      res.setEncoding('utf8');
      res.on('data', chunk => { text += chunk; });
      res.on('end', () => {
        if (res.statusCode !== 200) return reject(new Error(`Harness catalog HTTP ${res.statusCode}`));
        try { resolve(JSON.parse(text)); } catch (error) { reject(error); }
      });
    });
    req.setTimeout(15000, () => req.destroy(new Error('Harness catalog timeout')));
    req.on('error', reject);
    req.end(body);
  });
}
const bootstrap = await call(3082, `/session?host=${encodeURIComponent(publicUrl.host)}`, {
  Authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`,
});
async function rpc(method, args) {
  const response = await call(3080, `/api/${method}`, {
    Host: publicUrl.host, Origin: publicUrl.origin, Cookie: bootstrap.cookie.split(';')[0],
    'Content-Type': 'application/json',
  }, JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method, payload: { args } }));
  assert.equal(response.result?.ok, true, `Harness RPC rejected: ${method}`);
  return response.result.value;
}
// Only metadata is queried; no prompts, attachments or model requests are read/sent.
const inventory = await rpc('session/list', { _request: {} });
const session = inventory.items.find(value => !value.running);
assert.ok(session, 'No idle session is available for read-only catalog verification');
const result = await rpc('skills/list', { request: { sessionId: session.sessionId } });
const entry = result.skills.find(value => value.name === 'story-writing');
assert.ok(entry, 'Story-writing is missing from the live user-invocable catalog');
assert.ok(entry.description.toLowerCase().includes('рассказ'));
console.log(JSON.stringify({ liveCatalog: true, userInvocable: true, skill: entry.name, modelRequests: 0 }));
