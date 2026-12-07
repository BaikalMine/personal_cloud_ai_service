import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID } from 'node:crypto';

const address = Object.values(networkInterfaces()).flat().find(row => row.family === 'IPv4' && !row.internal).address;
const publicUrl = new URL(process.env.HARNESS_PUBLIC_URL);
async function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: address, port, path, method: body ? 'POST' : 'GET', headers }, response => {
      let text = '';
      response.setEncoding('utf8').on('data', chunk => { text += chunk; }).on('end', () => {
        if (response.statusCode !== 200) reject(new Error(`QA status ${response.statusCode}`));
        else { try { resolve(JSON.parse(text)); } catch (error) { reject(error); } }
      });
    });
    req.setTimeout(30000, () => req.destroy(new Error('QA timeout')));
    req.on('error', reject);
    req.end(body);
  });
}
const bootstrap = await call(3082, `/session?host=${encodeURIComponent(publicUrl.host)}`, {
  Authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`,
});
async function rpc(method, args) {
  const result = await call(3080, `/api/${method}`, {
    Host: publicUrl.host, Origin: publicUrl.origin,
    Cookie: bootstrap.cookie.split(';')[0], 'Content-Type': 'application/json',
  }, JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method, payload: { args } }));
  if (!result.result.ok) throw new Error(`QA RPC failed: ${method}`);
  return result.result.value;
}
const session = await rpc('session/create', { request: { cwd: '/workspace', agentPreset: 'ptc' } });
await rpc('session/prompt', { request: {
  sessionId: session.sessionId, requestId: randomUUID(), mode: 'queue',
  content: [{ type: 'text', text: 'Synthetic cancellation test. Do not inspect files.' }],
} });
const wait = ms => new Promise(resolve => setTimeout(resolve, ms));
try {
  for (let attempt = 0; attempt < 30; attempt++) {
    const state = await fetch('http://127.0.0.1:3999/qa/state').then(response => response.json());
    if (state.modelCalls && state.touches) break;
    await wait(1000);
    if (attempt === 29) throw new Error('QA stream/heartbeat not observed');
  }
} finally {
  await rpc('session/cancel', { request: { sessionId: session.sessionId } });
}
for (let attempt = 0; attempt < 30; attempt++) {
  const state = await fetch('http://127.0.0.1:3999/qa/state').then(response => response.json());
  if (!state.activeTasks && state.abortedStreams && state.ends) {
    console.log(JSON.stringify({ cancelled: true, ...state }));
    process.exit(0);
  }
  await wait(1000);
}
throw new Error('QA cancellation failed to release the task');
