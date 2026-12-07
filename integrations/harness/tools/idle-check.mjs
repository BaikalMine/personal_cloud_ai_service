import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID } from 'node:crypto';

const address = Object.values(networkInterfaces()).flat().find(x => x.family === 'IPv4' && !x.internal).address;
const publicUrl = new URL(process.env.HARNESS_PUBLIC_URL);
async function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: address, port, path, method: body ? 'POST' : 'GET', headers }, res => {
      let text = '';
      res.setEncoding('utf8');
      res.on('data', chunk => { text += chunk; });
      res.on('end', () => {
        if (res.statusCode !== 200) return reject(new Error(`Harness idle check HTTP ${res.statusCode}`));
        try { resolve(JSON.parse(text)); } catch { reject(new Error('Invalid idle check response')); }
      });
    });
    req.setTimeout(10000, () => req.destroy(new Error('Harness idle check timeout')));
    req.on('error', reject);
    req.end(body);
  });
}
const bootstrap = await call(3082, `/session?host=${encodeURIComponent(publicUrl.host)}`, {
  Authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`,
});
const value = await call(3080, '/api/session/list', {
  Host: publicUrl.host, Origin: publicUrl.origin, Cookie: bootstrap.cookie.split(';')[0],
  'Content-Type': 'application/json',
}, JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method: 'session/list', payload: { args: { _request: {} } } }));
if (!value.result?.ok || !Array.isArray(value.result.value?.items)) throw new Error('Session inventory unavailable');
const running = value.result.value.items.filter(x => x.running).length;
console.log(JSON.stringify({ running }));
if (running !== 0) process.exitCode = 2;
