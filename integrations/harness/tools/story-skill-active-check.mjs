import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID } from 'node:crypto';

const address = Object.values(networkInterfaces()).flat().find(value => value.family === 'IPv4' && !value.internal)?.address;
const publicUrl = new URL(process.env.HARNESS_PUBLIC_URL);
if (!address || !process.env.HARNESS_BOOTSTRAP_KEY) throw new Error('Harness bootstrap is not configured');
function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: address, port, path, method: body ? 'POST' : 'GET', headers }, res => {
      let text = ''; res.setEncoding('utf8'); res.on('data', part => { text += part; });
      res.on('end', () => { try { if (res.statusCode !== 200) throw new Error(`HTTP ${res.statusCode}`); resolve(JSON.parse(text)); } catch (err) { reject(err); } });
    });
    req.setTimeout(15000, () => req.destroy(new Error('Harness status timeout')));
    req.on('error', reject); req.end(body);
  });
}
const bootstrap = await call(3082, `/session?host=${encodeURIComponent(publicUrl.host)}`, { Authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}` });
const result = await call(3080, '/api/session/list', { Host: publicUrl.host, Origin: publicUrl.origin, Cookie: bootstrap.cookie.split(';')[0], 'Content-Type': 'application/json' }, JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method: 'session/list', payload: { args: { _request: {} } } }));
if (!result.result?.ok || !Array.isArray(result.result.value?.items)) throw new Error('Unable to confirm session state');
console.log(JSON.stringify({ activeSessions: result.result.value.items.filter(item => item.running).length }));
