import { readFile, writeFile } from 'node:fs/promises';
import { spawn } from 'node:child_process';
import { isIP } from 'node:net';
const subnet = process.env.HARNESS_EGRESS_CLIENT_SUBNET || '';
const [address, prefix] = subnet.split('/');
const privateAddress = /^10\./.test(address) || /^192\.168\./.test(address) || /^172\.(1[6-9]|2\d|3[01])\./.test(address);
const minPrefix = /^10\./.test(address) ? 8 : /^192\.168\./.test(address) ? 16 : 12;
if (isIP(address) !== 4 || !/^\d{1,2}$/.test(prefix || '') || Number(prefix) < minPrefix || Number(prefix) > 30 || !privateAddress || subnet.split('/').length !== 2) {
  throw new Error('A private Harness client subnet is required');
}
const template = await readFile('/etc/squid/harness.conf', 'utf8');
if (template.split('__CLIENT_SUBNET__').length !== 2) throw new Error('Invalid egress configuration');
await writeFile('/tmp/squid.conf', template.replace('__CLIENT_SUBNET__', subnet), { mode: 0o600 });
const child = spawn('/usr/sbin/squid', ['-N', '-f', '/tmp/squid.conf'], { stdio: 'inherit' });
child.on('error', () => process.exit(1));
child.on('exit', code => process.exit(code ?? 1));
for (const signal of ['SIGTERM', 'SIGINT']) process.on(signal, () => child.kill(signal));
