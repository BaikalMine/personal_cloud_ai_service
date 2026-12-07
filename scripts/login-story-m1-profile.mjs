import { execFile } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { createServer } from 'node:http';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const container = 'ai-gateway-harness-story-m1-local';
const origin = 'http://127.0.0.1:3190';
const readBootstrap = `async function main() {
  const url = process.env.HARNESS_PUBLIC_URL;
  if (url !== '${origin}/' || !['isolated-v2','admin-v2','off'].includes(process.env.HARNESS_STORY_M1)) throw Error('Wrong local profile');
  const binding = process.env.HARNESS_BIND_HOST;
  if (!/^\\d+\\.\\d+\\.\\d+\\.\\d+$/.test(binding || '')) throw Error('Bad local binding');
  const r = await fetch('http://' + binding + ':3082/session?host=127.0.0.1%3A3190', {
    headers: { authorization: 'Bearer ' + process.env.HARNESS_BOOTSTRAP_KEY }, signal: AbortSignal.timeout(7000),
  });
  if (!r.ok) throw Error('Login not ready');
  process.stdout.write((await r.json()).cookie);
}
main().catch(() => process.exit(1));`;

async function getCookie() {
  const { stdout } = await exec('docker.exe', ['exec', container, 'node', '-e', readBootstrap], { timeout: 12_000, maxBuffer: 4096 });
  const cookie = stdout.trim();
  if (!/^dsh-auth-[a-zA-Z0-9_-]+=[a-zA-Z0-9_.%-]+;[^\r\n]*; HttpOnly; SameSite=Strict(?:; Secure)?$/u.test(cookie)) {
    throw new Error('Unexpected native authentication format');
  }
  return cookie;
}

async function check(cookie) {
  const method = 'session/list';
  const send = headers => fetch(`${origin}/api/${method}`, {
    method: 'POST', headers: { origin, 'content-type': 'application/json', ...headers },
    body: JSON.stringify({ type: 'client-request', rpcId: 'local-story-native-auth-test', method, payload: { args: { _request: {} } } }),
    signal: AbortSignal.timeout(5000),
  });
  const anonymous = await send({});
  if (anonymous.ok && (await anonymous.json()).result?.ok) throw new Error('Local profile is not authenticated');
  const response = await send({ cookie: cookie.split(';')[0] });
  if (!response.ok || !(await response.json()).result?.ok) throw new Error('Native local login failed');
  console.log('Local Story profile: authenticated session API OK; anonymous request rejected.');
}

async function open(cookie) {
  const nonce = randomBytes(32).toString('base64url');
  await new Promise((resolve, reject) => {
    let completed = false;
    const server = createServer((req, res) => {
      if (completed || req.method !== 'GET' || req.url !== '/' + nonce || req.headers.host !== `127.0.0.1:${server.address().port}`) {
        res.writeHead(404, { 'cache-control': 'no-store' }).end();
        return;
      }
      completed = true;
      res.writeHead(303, { 'set-cookie': cookie, location: origin + '/', 'cache-control': 'no-store',
        'referrer-policy': 'no-referrer', connection: 'close' }).end();
      clearTimeout(deadline);
      server.close(resolve);
    });
    const deadline = setTimeout(() => { server.close(); reject(new Error('Local login expired')); }, 45000);
    server.on('error', error => { clearTimeout(deadline); reject(error); });
    server.listen(0, '127.0.0.1', () => {
      const url = `http://127.0.0.1:${server.address().port}/${nonce}`;
      exec('rundll32.exe', ['url.dll,FileProtocolHandler', url], { timeout: 15000 }).catch(() => {
        if (!completed) { clearTimeout(deadline); server.close(); reject(new Error('Could not open local browser')); }
      });
    });
  });
}

try {
  if (process.argv.length !== 3 || !['--open', '--check'].includes(process.argv[2])) throw new Error('Invalid command');
  const cookie = await getCookie();
  if (process.argv[2] === '--open') await open(cookie);
  else await check(cookie);
} catch {
  console.error('Could not sign in to the local Story Writing profile. Check that Docker and the test container are running, then retry.');
  process.exitCode = 1;
}
