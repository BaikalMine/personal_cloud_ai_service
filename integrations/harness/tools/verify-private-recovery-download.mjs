import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { createHash } from 'node:crypto';

try {
  const address = Object.values(networkInterfaces()).flat().find(value => value.family === 'IPv4' && !value.internal).address;
  const origin = new URL(process.env.HARNESS_PUBLIC_URL);
  const bootstrap = await new Promise((resolve, reject) => {
    const req = request({ hostname: address, port: 3082, path: `/session?host=${encodeURIComponent(origin.host)}`, headers: { Authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}` } }, response => {
      let text = '';
      response.on('data', chunk => { text += chunk; });
      response.on('end', () => { try { if (response.statusCode !== 200) throw new Error(); resolve(JSON.parse(text)); } catch { reject(new Error('bootstrap_unavailable')); } });
    });
    req.setTimeout(10000, () => req.destroy(new Error('timeout'))); req.on('error', reject); req.end();
  });
  const query = new URLSearchParams({ sessionId: process.argv[2], path: process.argv[3] });
  const result = await new Promise((resolve, reject) => {
    const req = request({ hostname: address, port: 3080, path: `/api/gateway-files/download?${query}`, headers: { Host: origin.host, Origin: origin.origin, Cookie: bootstrap.cookie.split(';')[0] } }, response => {
      const hash = createHash('sha256'); let bytes = 0;
      response.on('data', chunk => { bytes += chunk.length; hash.update(chunk); });
      response.on('end', () => resolve({ status: response.statusCode, bytes, content_length: Number(response.headers['content-length']), sha256: hash.digest('hex'), body_disclosed: false }));
    });
    req.setTimeout(15000, () => req.destroy(new Error('timeout'))); req.on('error', reject); req.end();
  });
  console.log(JSON.stringify(result));
  if (result.status !== 200 || result.bytes !== result.content_length) process.exitCode = 1;
} catch { console.error('private_download_verification_failed'); process.exitCode = 1; }
