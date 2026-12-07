import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';

const [outputFile] = process.argv.slice(2);
assert(outputFile, 'Usage: node audit-023-alpha3.mjs NEW_REPORT_JSON');
const pristineImage = 'ai-gateway-harness:0.2.2-rc.4-deps';
const targetImage = 'ai-gateway-harness:0.2.3-alpha.3-deps';
const composeFile = 'C:/ai-access-gateway/docker-compose.override.yml';
const services = ['harness', 'harness-users'];
const docker = (...args) => execFileSync('docker', args, { encoding: 'utf8', maxBuffer: 32 * 1024 * 1024 }).trim();
const sha = data => createHash('sha256').update(data).digest('hex');
const liveConfigBytes = readFileSync(composeFile);
const override = JSON.parse(liveConfigBytes);

const inventory = String.raw`
const fs = require('node:fs');
const crypto = require('node:crypto');
const path = require('node:path');
const root = '/opt/harness/node_modules';
const scopes = ['@deepseek-ai', '@ai-gateway', '@koromix', '@earendil-works'];
const files = {}, packages = {};
function ls(file) {
  try { return fs.readdirSync(file, { withFileTypes: true }); }
  catch (error) { if (error.code === 'ENOENT') return []; throw error; }
}
function walk(dir) {
  for (const entry of ls(path.join(root, dir))) {
    const leaf = path.join(dir, entry.name);
    const full = path.join(root, leaf);
    if (entry.isDirectory()) walk(leaf);
    else if (entry.isFile()) files[leaf] = crypto.createHash('sha256').update(fs.readFileSync(full)).digest('hex');
    else if (entry.isSymbolicLink()) files[leaf] = 'symlink:' + fs.readlinkSync(full);
  }
}
for (const scope of scopes) {
  for (const entry of ls(path.join(root, scope))) {
    const name = scope + '/' + entry.name;
    const manifest = path.join(root, name, 'package.json');
    if (!fs.existsSync(manifest)) continue;
    const {version, engines, exports: exp} = JSON.parse(fs.readFileSync(manifest));
    packages[name] = {version, engines, exports: exp};
  }
  walk(scope);
}
console.log(JSON.stringify({node:process.versions.node, packages, files}));
`;

function describe(path, localHash, oldHash, alpha) {
  if (path.startsWith('@ai-gateway/')) return 'managed-package';
  const nextHash = alpha[path];
  if (localHash === nextHash) return 'already-identical-upstream';
  if (oldHash === nextHash && oldHash) return 'unchanged-upstream-base';
  if (!oldHash && nextHash) return 'path-collision';
  if (!oldHash && !nextHash) return 'local-addition-review';
  if (!nextHash) return 'upstream-path-removed';
  return 'upstream-file-changed';
}

const rc4Image = docker('image','inspect','--format','{{.Id}}',pristineImage);
const pristine = JSON.parse(docker('run','--rm','--network','none','--entrypoint','node',rc4Image,'-e',inventory));
assert.equal(pristine.packages['@deepseek-ai/dsh'].version,'0.2.2-rc.4');
const alphaImage = docker('image','inspect','--format','{{.Id}}',targetImage);
const alpha = JSON.parse(docker('run','--rm','--network','none','--entrypoint','node',alphaImage,'-e',inventory));
assert.equal(alpha.node, '24.22.3');
assert.equal(alpha.packages['@deepseek-ai/dsh'].version, '0.2.3-alpha.3');
const report = {state:'audit-only-not-deployable', pristineRC4Image:rc4Image, target:{image:alphaImage,node:alpha.node,packages:alpha.packages}, composeSHA256:sha(liveConfigBytes), services:{}};
for (const service of services) {
  const name = 'ai-gateway-' + service;
  const image = docker('inspect','--format','{{.Image}}',name);
  const configured = override.services[service].image;
  assert.equal(docker('image','inspect','--format','{{.Id}}',configured), image, service + ': Compose image differs from runtime');
  const mounts = JSON.parse(docker('inspect','--format','{{json .Mounts}}',name)).map(({Type,Name,Destination,RW}) => ({Type,Name,Destination,RW}));
  const live = JSON.parse(docker('exec',name,'node','-e',inventory));
  assert.equal(live.packages['@deepseek-ai/dsh'].version,'0.2.2-rc.4');
  const keys = [...new Set([...Object.keys(pristine.files), ...Object.keys(live.files)])].sort();
  const deltas = keys.filter(path => pristine.files[path] !== live.files[path]).map(path => ({
    path, rc4:pristine.files[path] ?? null, deployed:live.files[path] ?? null, alpha:alpha.files[path] ?? null,
    disposition:describe(path, live.files[path], pristine.files[path], alpha.files),
  }));
  report.services[service] = {image, configured, node:live.node, mounts, packages:live.packages, deltas};
  const counts = {};
  for (const {disposition} of deltas) counts[disposition] = (counts[disposition] ?? 0) + 1;
  console.log(service, 'source deltas:', JSON.stringify(counts));
}
assert.equal(sha(readFileSync(composeFile)),report.composeSHA256,'Compose changed during audit');
for (const service of services) assert.equal(docker('inspect','--format','{{.Image}}','ai-gateway-'+service),report.services[service].image);
writeFileSync(resolve(outputFile),JSON.stringify(report,null,2)+'\n',{flag:'wx'});
