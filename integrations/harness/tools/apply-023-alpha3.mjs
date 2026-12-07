import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFile, mkdir, writeFile, copyFile, readdir, lstat } from 'node:fs/promises';
import { dirname, join, relative } from 'node:path';
import { execFileSync } from 'node:child_process';
import { alpha3Inputs, patchAlpha3Client } from '../ui/patch-ui-023-alpha3.mjs';
import { patchCompactionRetry } from '../ui/patch-compaction-retry.mjs';
import { reconcileUi022 } from '../ui/reconcile-ui-022.mjs';
import merge from './merge-native-ru-022.cjs';

const modules = '/opt/harness/node_modules';
const ui = join(modules, '@ai-gateway/harness-ui');
const native = name => join(modules, '@deepseek-ai/dsh-client-ui-' + name, 'lib/client.js');
const [verified] = process.argv.slice(2);
const digest = value => createHash('sha256').update(value).digest('hex');
const gateway = join(ui, 'index.mjs');
const gatewayCode = await readFile(gateway, 'utf8');
assert([
  'b57519c657bae97ffe940495c6a945b0c20ad75db88c7555d1cde99bc868318a',
  'a07dcdf56c680e6396fbac9e1280a0764eb88e3cda4df66b835c1333b361fad6',
].includes(digest(gatewayCode)), 'Unexpected deployed Gateway plugin');
const oldToolAdapter = "const { NativeToolExecutor } = await import('@deepseek-ai/dsh-tool-executor-native');\n    agent.ctx.tools.setExecutor(new NativeToolExecutor(agent.ctx));";
assert.equal(gatewayCode.split(oldToolAdapter).length, 2);
const alphaToolAdapter = "const { NativeToolRegistry } = await import('@deepseek-ai/dsh-tool-registry-native');\n    agent.ctx.tools.setRoot(new NativeToolRegistry());";
await writeFile(gateway, gatewayCode.replace(oldToolAdapter, alphaToolAdapter));
execFileSync(process.execPath, ['--check', gateway]);

const mnemon = '/opt/mnemon-plugins/node_modules/dsh-mnemon/lib/index.js';
const memoryPlugin = await readFile(mnemon, 'utf8');
assert.equal(digest(memoryPlugin), '29e37a8cdd8917cf35b44698b7f90b3d5db57c6b6a4a67eb408b00a96ff6c350');
const oldKey = 'const root = ctx.root ?? ctx;';
assert.equal(memoryPlugin.split(oldKey).length, 2);
// The injected profile context stays stable across reloads without accessing Cordis internals.
let memoryAlpha = memoryPlugin.replace(oldKey, 'const root = profile ?? ctx;');
// Match the registered routing order; give strategy its own stable adjacent order.
for (const [anchor, order] of [['name: STRATEGY_SECTION_NAME,\n\t\ttext: view.guidance.system', 151],
  ['name: GUIDANCE_SECTION_NAME,\n\t\ttext: view.guidance?.routing', 150]]) {
  assert.equal(memoryAlpha.split(anchor).length, 2, 'Mnemon section anchor');
  memoryAlpha = memoryAlpha.replace(anchor, anchor.replace('\n', `\n\t\torder: ${order},\n`));
}
await writeFile(mnemon, memoryAlpha);
execFileSync(process.execPath, ['--check', mnemon]);
const report = JSON.parse(await readFile(join(verified, 'runtime-anchor-report.json')));
assert.equal(report.target, '0.2.3-alpha.3');
assert.equal(process.versions.node, '24.22.3');
const saved = new Set();
const groups = [
  'koffi-musl', 'gpu-task-header-and-model-transport', 'large-bash', 'durable-compact',
  'agent-loop-combined', 'story-references', 'read-continuation', 'compaction-presets', 'memory-compaction',
];
for (const name of groups) {
  const entry = report.results.find(group => group.name === name);
  assert.equal(entry?.state, 'anchors-and-syntax-pass');
  for (const [file, { before, after }] of Object.entries(entry.changed)) {
    assert.match(file, /^@[a-z0-9-]+\/[a-z0-9-]+\/[A-Za-z0-9._/-]+$/u);
    assert(!file.split('/').includes('..') && !saved.has(file));
    saved.add(file);
    const bytes = await readFile(join(verified, 'provisional', name, file));
    assert.equal(digest(bytes), after, file);
    const dest = join(modules, file);
    const original = await readFile(dest).catch(err => { if (err.code !== 'ENOENT') throw err; return null; });
    assert.equal(original && digest(original), before, file);
    await mkdir(dirname(dest), { recursive: true });
    await writeFile(dest, bytes);
    if (/\.m?js$/.test(file)) execFileSync(process.execPath, ['--check', dest]);
  }
}
const compactionBundle = '@deepseek-ai/dsh-compaction-basic/lib/index.js';
assert(saved.has(compactionBundle), 'Missing verified memory-compaction overlay');
const compactionPath = join(modules, compactionBundle);
const compactionRetry = patchCompactionRetry(await readFile(compactionPath, 'utf8'));
await writeFile(compactionPath, compactionRetry);
execFileSync(process.execPath, ['--check', compactionPath]);
for (const name of Object.keys(alpha3Inputs)) {
  const dest = native(name);
  assert((await lstat(dest)).isFile());
  await writeFile(dest, patchAlpha3Client(name, await readFile(dest, 'utf8')));
}

for (const file of ['build.mjs', 'managed-settings.mjs']) {
  await copyFile(new URL('../ui/' + file, import.meta.url), join(ui, file));
}
await reconcileUi022(ui, modules);
const locale = merge.applyMerge(modules, ui);
execFileSync(process.execPath, [join(ui, 'build.mjs')], { stdio: 'inherit', env: {
  ...process.env,
  HARNESS_UI_RUNTIME: '0.2.3-alpha.3',
  HARNESS_NATIVE_MODULES_ROOT: modules,
  HARNESS_SETTINGS_CLIENT_PATH: native('settings'),
  HARNESS_MANAGED_SETTINGS_ORIGINS: 'https://ai.neurodock.ru',
} });
execFileSync(process.execPath, ['--check', join(ui, 'client.js')]);
const clientInputs = Object.fromEntries(await Promise.all(
  (await readdir(ui)).filter(name => /^ru-.*\.json$/.test(name) || name === 'client.js')
    .map(async name => [relative('/opt/harness', join(ui, name)), digest(await readFile(join(ui, name)))]),
));
const built = { version: report.target, native: Object.keys(alpha3Inputs), runtime: [...saved],
  compactionRetry: { file: compactionBundle, sha256: digest(compactionRetry) }, locale, clientInputs };
await writeFile('/opt/harness/alpha3-build-receipt.json', JSON.stringify(built, null, 2) + '\n');
