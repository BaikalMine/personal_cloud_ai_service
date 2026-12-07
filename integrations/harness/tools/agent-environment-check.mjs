import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID } from 'node:crypto';
const address = Object.values(networkInterfaces()).flat().find(x => x.family === 'IPv4' && !x.internal).address;
const publicUrl = new URL(process.env.HARNESS_PUBLIC_URL);
async function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: address, port, path, method: body ? 'POST' : 'GET', headers }, res => {
      let text = ''; res.setEncoding('utf8').on('data', chunk => { text += chunk; }).on('end', () => {
        if (res.statusCode !== 200) return reject(new Error(`Environment QA HTTP ${res.statusCode}`));
        try { resolve(JSON.parse(text)); } catch { reject(new Error('Invalid QA reply')); }
      });
    });
    req.setTimeout(15000, () => req.destroy(new Error('Environment QA timeout')));
    req.on('error', reject); req.end(body);
  });
}
const bootstrap = await call(3082, `/session?host=${encodeURIComponent(publicUrl.host)}`, {
  Authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`,
});
async function rpc(method, args) {
  const reply = await call(3080, `/api/${method}`, {
    Host: publicUrl.host, Origin: publicUrl.origin, Cookie: bootstrap.cookie.split(';')[0], 'Content-Type': 'application/json',
  }, JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method, payload: { args } }));
  if (!reply.result?.ok) throw new Error(`Environment QA RPC failed: ${method}`);
  return reply.result.value;
}
const inventory = await rpc('session/list', { _request: {} });
if (inventory.items.some(item => item.running)) throw new Error('Another Harness task is active');
const session = await rpc('session/create', { request: { cwd: '/workspace', agentPreset: 'ptc' } });
await rpc('session/selectModel', { request: { sessionId: session.sessionId, provider: 'ollama-local',
  model: process.env.QA_MODEL || 'fixture' } });
await rpc('session/prompt', { request: { sessionId: session.sessionId, requestId: randomUUID(), mode: 'queue',
  content: [{ type: 'text', text: 'Environment integration test only: use bash to check python3 -m pip --version and fetch https://pypi.org/simple/pyfiglet/ with curl. Then reply ENVIRONMENT_CHECK_COMPLETE. Do not access uploaded files or other tools.' }] } });
try {
  for (let i = 0; i < 90; i++) {
    await new Promise(resolve => setTimeout(resolve, 2000));
    const list = await rpc('session/list', { _request: {} });
    const current = list.items.find(item => item.sessionId === session.sessionId);
    if (!current || current.running || current.blank) continue;
    const projection = await rpc('session/projections', { request: { sessionId: session.sessionId } });
    const page = await rpc('session/page', { request: { address: { kind: 'session', sessionId: session.sessionId },
      throughSeq: projection.asOfSeq, maxMessages: 16 } });
    const events = (page.records || page.items || []).map(row => row.event);
    const results = events.filter(event => event?.type === 'tool/result');
    if (!results.length || results.some(event => event.data.message?.isError || event.data.error) ||
      !JSON.stringify(page).includes('ENVIRONMENT_CHECK_COMPLETE')) throw new Error('Environment agent test failed');
    console.log(JSON.stringify({ completed: true, toolResults: results.length, toolErrors: 0 }));
    process.exit(0);
  }
  throw new Error('Environment agent test timed out');
} finally {
  await rpc('session/cancel', { request: { sessionId: session.sessionId } });
}
