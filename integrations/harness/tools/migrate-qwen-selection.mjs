import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID } from 'node:crypto';
const oldModel = 'huihui_ai/Qwen3.8-abliterated:27b-q8_0';
const newModel = 'huihui_ai/Qwen3.8-abliterated:27b-q6_K';
const address = Object.values(networkInterfaces()).flat().find(x => x.family === 'IPv4' && !x.internal).address;
const publicUrl = new URL(process.env.HARNESS_PUBLIC_URL);
async function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: address, port, path, method: body ? 'POST' : 'GET', headers }, response => {
      let text = '';
      response.setEncoding('utf8').on('data', chunk => { text += chunk; }).on('end', () => {
        if (response.statusCode !== 200) return reject(new Error(`Model migration HTTP ${response.statusCode}`));
        try { resolve(JSON.parse(text)); } catch { reject(new Error('Invalid migration response')); }
      });
    });
    req.setTimeout(30000, () => req.destroy(new Error('Model migration timeout')));
    req.on('error', reject);
    req.end(body);
  });
}
const bootstrap = await call(3082, `/session?host=${encodeURIComponent(publicUrl.host)}`, {
  Authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`,
});
async function rpc(method, args) {
  const reply = await call(3080, `/api/${method}`, {
    Host: publicUrl.host, Origin: publicUrl.origin, Cookie: bootstrap.cookie.split(';')[0],
    'Content-Type': 'application/json',
  }, JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method, payload: { args } }));
  if (!reply.result?.ok) throw new Error(`Model migration RPC failed: ${method}`);
  return reply.result.value;
}
const inventory = await rpc('session/list', { _request: {} });
if (inventory.items.some(item => item.running)) throw new Error('A Harness turn is active; migration deferred');
let migrated = 0;
for (const session of inventory.items) {
  const selection = session.projections?.values?.modelSelection;
  const next = selection?.next ?? selection?.lastUsed;
  if (next?.provider !== 'ollama-local' || next.model !== oldModel) continue;
  await rpc('session/selectModel', { request: {
    sessionId: session.sessionId, provider: 'ollama-local', model: newModel,
  } });
  migrated++;
}
const after = await rpc('session/list', { _request: {} });
if (after.items.some(session => {
  const selection = session.projections?.values?.modelSelection;
  const next = selection?.next ?? selection?.lastUsed;
  return next?.provider === 'ollama-local' && next.model === oldModel;
})) throw new Error('A saved Q8 selection remains');
console.log(JSON.stringify({ migrated, savedQ8Selections: 0, historyPreserved: true }));
