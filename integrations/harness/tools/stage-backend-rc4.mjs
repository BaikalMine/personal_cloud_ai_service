// Produce a sparse overlay, never patch the installed tree. Input: package code only.
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { access, copyFile, mkdir, mkdtemp, readFile, unlink, writeFile } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { rootAgent } from '../ui/narration-recovery.mjs';

const harness = fileURLToPath(new URL('../', import.meta.url));
const artifacts = resolve(harness, '../../artifacts');
const pristine = join(artifacts, 'harness-022-rc4-candidate/node_modules');
const pkg = name => '@deepseek-ai/dsh-' + name;
const bundle = name => pkg(name) + '/lib/index.js';
const koffi = '@koromix/koffi-linux-x64';
const presets = ['standard', 'cordis', 'ptc'].map(name => pkg('web-app') + '/presets/' + name + '.patch.yml');
const paths = [
  ...['agent-loop', 'bash-local', 'command-compact', 'compaction-basic', 'llm-pi-ai',
    'session-persistence-jsonl', 'session-projection-cache', 'skill-filesystem', 'tool-fs', 'workspace'].map(bundle),
  ...presets, koffi + '/index.js',
];
const helpers = [pkg('skill-filesystem') + '/lib/gateway-skill-references.mjs', pkg('tool-fs') + '/lib/gateway-read-continuation.mjs'];
const manifest = async file => JSON.parse(await readFile(file, 'utf8'));
const sha = async file => createHash('sha256').update(await readFile(file)).digest('hex');
const version = (await manifest(join(pristine, '@deepseek-ai/dsh/package.json'))).version;
if (version !== '0.2.2-rc.4') throw Error('Expected pristine rc.4');
const before = {};
for (const file of paths) before[file] = await sha(join(pristine, file));
for (const file of helpers) {
  try { await access(join(pristine, file)); } catch (err) { if (err.code === 'ENOENT') continue; throw err; }
  throw Error('Already patched: ' + file);
}
const stage = await mkdtemp(join(artifacts, 'harness-022-backend-rc4-'));
const root = join(stage, 'overlay');
for (const file of paths) {
  const dest = join(root, file);
  await mkdir(dirname(dest), {recursive:true});
  await copyFile(join(pristine, file), dest);
}
// Koffi checks its version during patching; its manifest is not part of the overlay.
await copyFile(join(pristine, koffi, 'package.json'), join(root, koffi, 'package.json'));
const dest = name => join(root, bundle(name));
for (const [script, ...args] of [
  ['tools/patch-koffi-musl.mjs', join(root, koffi)],
  ['tools/patch-task-session.mjs', dest('llm-pi-ai')],
  ['patch-local-model-fetch.mjs', dest('llm-pi-ai')],
  ['patch-large-bash.mjs', dest('bash-local')],
  ['patch-durable-compact.mjs', dest('command-compact')],
  ['tools/patch-auto-continue.mjs', dest('agent-loop')],
  ['tools/patch-inbox-admission.mjs', dest('agent-loop')],
  ['ui/patch-skill-references.mjs', root],
  ['ui/patch-read-continuation.mjs', root],
  ['ui/patch-compaction.mjs', root],
  ['ui/patch-memory-compaction.mjs', dest('compaction-basic')],
  ['ui/patch-archive-delete.mjs', root, '--backend-only'],
]) {
  execFileSync(process.execPath, [join(harness, script), ...args], {
    stdio:'inherit', env:{...process.env, NODE_PATH:pristine},
  });
}
await unlink(join(root, koffi, 'package.json'));
const files = {};
for (const file of [...paths, ...helpers]) {
  const patched = await sha(join(root, file));
  if (before[file] && (patched === before[file] || before[file] !== await sha(join(pristine, file)))) {
    throw Error('Missing patch or changed source: ' + file);
  }
  if (/\.m?js$/.test(file)) execFileSync(process.execPath, ['--check', join(root, file)]);
  files[file] = {pristine:before[file] ?? null, patched};
}
// Patch the deployed plugin, which can differ from the newer integration checkout.
const plugin = '@ai-gateway/harness-ui/';
const narration = plugin + 'narration-recovery.mjs';
const deployed = join(artifacts, 'harness-022-rc4-audit/deployed', narration);
const source = await readFile(deployed, 'utf8');
const old = `function rootAgent(ctx, agent) {
  try { return agent.session.header?.origin !== 'subagent' && ctx.get('agents').roots().includes(agent); }
  catch { return false; }
}`;
if (source.split(old).length !== 2) throw Error('Unexpected deployed root-agent check');
await mkdir(join(root, plugin), {recursive:true});
await writeFile(join(root, narration), source.replace(old, () => rootAgent.toString()));
files[narration] = {deployed:await sha(deployed), patched:await sha(join(root, narration))};
await writeFile(join(stage, 'receipt.json'), JSON.stringify({version, files}, null, 2) + '\n');
console.log(stage);
