import { spawn } from 'node:child_process';
import { createServer, request } from 'node:http';
import { modelsFor } from './reasoning-fixture-models.mjs';

const role = process.argv[2];
const models = modelsFor(role);
const host = '127.0.0.1:38196';
const origin = 'http://' + host;
const key = 'qa-reasoning-'.repeat(4);
const authorization = 'Bearer ' + key;
const entry = role === 'admin' ? '/opt/harness/mnemon-entry.mjs' : '/opt/harness-users/server.mjs';
const child = spawn(process.execPath, [entry], { stdio: 'inherit', env: {
  PATH: process.env.PATH, HOME: '/workspace', LANG: 'C.UTF-8',
  DSH_HOME: '/data/dsh', XDG_CACHE_HOME: '/data/cache',
  NARB_DISABLE_NATIVE_CACHE: '1',
  HARNESS_PUBLIC_URL: origin + '/harness/', HARNESS_BIND_HOST: '127.0.0.1',
  HARNESS_BOOTSTRAP_KEY: key, HARNESS_TENANT_KEY: key, HARNESS_MODEL_KEY: key,
  HARNESS_GATEWAY_URL: 'http://127.0.0.1:8099', HARNESS_MODEL_URL: 'http://127.0.0.1:8099/v1',
  HARNESS_MODELS: JSON.stringify(models), HARNESS_TEST_DIAGNOSTICS: 'true',
} });
child.on('exit', code => process.exit(code || 1));
process.on('SIGTERM', () => child.kill('SIGTERM'));

// No inference is needed for picker QA. Refuse every generation request.
createServer((req, res) => {
  const path = new URL(req.url, origin).pathname;
  if (req.method === 'GET' && path === '/internal/harness-users/201/access' && req.headers.authorization === authorization) {
    return res.writeHead(200, { 'Content-Type': 'application/json' }).end('{"allowed":true}');
  }
  if (req.method === 'GET' && ['/v1/models', '/internal/harness-users/201/v1/models'].includes(path)) {
    return res.writeHead(200, { 'Content-Type': 'application/json' })
      .end(JSON.stringify({ data: models.map(({ id }) => ({ id, object: 'model' })) }));
  }
  res.writeHead(404).end();
}).listen(8099, '127.0.0.1');

let adminCookie;
async function target(req) {
  const headers = { ...req.headers, host };
  delete headers.cookie;
  if (role === 'users') {
    headers.authorization = authorization;
    headers['x-harness-user'] = '201';
  } else {
    if (!adminCookie) {
      const response = await fetch('http://127.0.0.1:3082/session?host=' + encodeURIComponent(host), { headers: { authorization } });
      if (!response.ok) throw new Error('Synthetic admin is not ready');
      adminCookie = (await response.json()).cookie.split(';')[0];
    }
    headers.cookie = adminCookie;
  }
  return { hostname: '127.0.0.1', port: role === 'admin' ? 3080 : 8098, path: req.url.slice(8), headers };
}

const proxy = createServer(async (req, res) => {
  if (!req.url.startsWith('/harness/')) return res.writeHead(404).end();
  try {
    const upstream = request({ ...await target(req), method: req.method }, response => {
      res.writeHead(response.statusCode, response.headers);
      response.pipe(res);
    });
    upstream.on('error', () => res.destroy());
    req.pipe(upstream);
  } catch { res.writeHead(503).end(); }
});
proxy.on('upgrade', async (req, socket, head) => {
  if (!req.url.startsWith('/harness/')) return socket.destroy();
  try {
    const upstream = request(await target(req));
    socket.on('error', () => upstream.destroy());
    socket.on('close', () => upstream.destroy());
    upstream.on('upgrade', (res, peer, data) => {
      socket.write('HTTP/1.1 101 Switching Protocols\r\n' +
        Object.entries(res.headers).map(([name, value]) => `${name}: ${value}\r\n`).join('') + '\r\n');
      if (data.length) socket.write(data);
      if (head.length) peer.write(head);
      peer.on('error', () => socket.destroy());
      peer.pipe(socket).pipe(peer);
    });
    upstream.on('response', () => socket.destroy());
    upstream.on('error', () => socket.destroy());
    upstream.end();
  } catch { socket.destroy(); }
});
proxy.listen(8096, '127.0.0.1');
