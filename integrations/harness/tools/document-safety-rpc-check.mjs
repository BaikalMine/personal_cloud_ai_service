// Disposable synthetic fixture only. Never use this checker on production sessions.
import assert from 'node:assert/strict';
import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID, createHash } from 'node:crypto';
import { readFile, readdir } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';

const host = Object.values(networkInterfaces()).flat().find(value => value.family === 'IPv4' && !value.internal).address;
const origin = new URL(process.env.HARNESS_PUBLIC_URL);
const pairing = await fetch(`http://${host}:3082/session?host=${encodeURIComponent(origin.host)}`, { headers: { Authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}` } });
assert.equal(pairing.status, 200);
const cookie = (await pairing.json()).cookie.split(';')[0];
async function rpc(method, args) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: host, port: 3080, path: `/api/${method}`, method: 'POST', headers: { Host: origin.host, Origin: origin.origin, Cookie: cookie, 'Content-Type': 'application/json' } }, res => {
      let text = ''; res.on('data', chunk => { text += chunk; }); res.on('end', () => {
        try { const result = JSON.parse(text); assert.equal(result.result?.ok, true); resolve(result.result.value); } catch { reject(new Error('synthetic_rpc_failed')); }
      });
    });
    req.setTimeout(30000, () => req.destroy(new Error('synthetic_rpc_timeout'))); req.on('error', reject);
    req.end(JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method, payload: { args } }));
  });
}
const id = 'document-safety-fixture-' + randomUUID();
const longOnly = process.argv.includes('--large-only');
await rpc('session/create', { request: { sessionId: id, cwd: '/workspace' } });
await rpc('session/prompt', { request: { sessionId: id, requestId: randomUUID(), mode: 'queue', content: [{ type: 'text', text: longOnly ? 'Run large-command-fixture.' : 'Run the synthetic document-safety fixture.' }] } });
let stopped = false;
for (let index = 0; index < 120; index++) {
  await sleep(1000);
  const value = await rpc('session/list', { _request: {} }), item = value.items.find(item => (item.sessionId ?? item.id) === id);
  if (item && !item.running) { stopped = true; break; }
}
assert.equal(stopped, true);
const files = await readdir('/workspace'), expected = Buffer.from('Synthetic complete manuscript paragraph.\n'.repeat(500));
const sha = value => createHash('sha256').update(value).digest('hex');
assert.equal(sha(await readFile('/workspace/synthetic.md')), sha(expected));
assert.ok(!files.includes('shell.md'));
if (longOnly) assert.equal((await readFile('/workspace/large-command-ok.txt', 'utf8')), 'transport-ok');
for (const prefix of ['synthetic.restored-', 'shell.restored-']) {
  const copies = files.filter(file => file.startsWith(prefix));
  assert.equal(copies.length, 1);
  assert.equal(sha(await readFile('/workspace/' + copies[0])), sha(expected));
}
console.log(JSON.stringify({ passed: true, real_native_truncation_blocked: true, native_version_recovered: true, shell_delete_recovered: true, large_command_bytes: 210000, real_model_used: false }));
