import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID } from 'node:crypto';
const address = Object.values(networkInterfaces()).flat().find(x => x.family === 'IPv4' && !x.internal).address;
const publicUrl = new URL(process.env.HARNESS_PUBLIC_URL);
async function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: address, port, path, method: body ? 'POST' : 'GET', headers }, response => {
      let text = '';
      response.setEncoding('utf8').on('data', chunk => { text += chunk; }).on('end', () => {
        if (response.statusCode !== 200) return reject(new Error(`Retention QA status ${response.statusCode}`));
        try { resolve(JSON.parse(text)); } catch { reject(new Error('Invalid QA response')); }
      });
    });
    req.setTimeout(30000, () => req.destroy(new Error('Retention QA timeout')));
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
  if (!reply.result?.ok) throw new Error(`Retention QA RPC failed: ${method}`);
  return reply.result.value;
}
const inventory = await rpc('session/list', { _request: {} });
if (inventory.items.some(item => item.running)) throw new Error('Another Harness turn is active');
const session = await rpc('session/create', { request: { cwd: '/workspace', agentPreset: 'ptc' } });
await rpc('session/selectModel', { request: {
  sessionId: session.sessionId, provider: 'ollama-local', model: 'huihui_ai/Qwen3.8-abliterated:27b-q6_K',
} });
await rpc('session/prompt', { request: {
  sessionId: session.sessionId, requestId: randomUUID(), mode: 'queue',
  content: [{ type: 'text', text: 'Integration check only: invoke the bash tool once with exactly the command sleep 25, then reply CHECK_COMPLETE. Do not inspect, read, execute or modify any files. Do not invoke any other tools.' }],
} });
console.log(JSON.stringify({ stage: 'admitted', sessionId: session.sessionId }));
let pauseSeen = false;
for (let attempt = 0; attempt < 180; attempt++) {
  await new Promise(resolve => setTimeout(resolve, 2000));
  const list = await rpc('session/list', { _request: {} });
  const current = list.items.find(item => item.sessionId === session.sessionId);
  const projection = await rpc('session/projections', { request: { sessionId: session.sessionId } });
  const page = await rpc('session/page', { request: {
    address: { kind: 'session', sessionId: session.sessionId }, throughSeq: projection.asOfSeq, maxMessages: 12,
  } });
  const events = (page.records || page.items || []).map(item => item.event);
  const calls = events.filter(event => event?.type === 'tool/call');
  const results = events.filter(event => event?.type === 'tool/result');
  if (calls.length > results.length && !pauseSeen) {
    pauseSeen = true;
    console.log(JSON.stringify({ stage: 'tool-pause', model: 'Qwen 27B Q6' }));
  }
  if (current && !current.running && !current.blank) {
    const text = JSON.stringify(page);
    const steps = events.filter(event => event?.type === 'step/start').length;
    const failed = results.some(event => event.data.message.isError || event.data.error);
    if (!pauseSeen || !calls.length || steps < 2 || failed || text.includes('gpu_busy')) throw new Error('Retention QA did not complete cleanly');
    console.log(JSON.stringify({ stage: 'finished', steps, toolErrors: 0, gpuBusyObserved: false }));
    process.exit(0);
  }
}
await rpc('session/cancel', { request: { sessionId: session.sessionId } });
throw new Error('Synthetic retention QA timed out and was cancelled');
