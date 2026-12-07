import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const input = fileURLToPath(new URL('../', import.meta.url));
const modules = '/opt/harness/node_modules';
const out = resolve(process.argv[2] ?? '/tmp/alpha-probe-output');
const pkg = name => '@deepseek-ai/dsh-' + name;
const js = name => pkg(name) + '/lib/index.js';
const dsh = JSON.parse(readFileSync(join(modules, '@deepseek-ai/dsh/package.json')));
assert.equal(dsh.version, '0.2.3-alpha.3');
assert.equal(process.versions.node, '24.22.3');
const cli = typeof dsh.bin === 'string' ? dsh.bin : dsh.bin.dsh;
const version = spawnSync(process.execPath, [join(modules,'@deepseek-ai/dsh',cli),'--version'], {
  encoding:'utf8', timeout:15000, env:{PATH:process.env.PATH,HOME:'/tmp',DSH_HOME:mkdtempSync(join(tmpdir(),'dsh-alpha-home-'))},
});
assert.equal(version.status, 0, version.stderr || 'DSH CLI version failed');
assert.match(version.stdout, /0\.2\.3-alpha\.3/);

const bundles = names => names.map(js);
const presets = ['standard', 'ptc', 'cordis'].map(name => pkg('web-app') + '/presets/' + name + '.patch.yml');
const koffi = '@koromix/koffi-linux-x64';
const groups = [
  ['koffi-musl', [koffi + '/package.json', koffi + '/index.js'], [['tools/patch-koffi-musl.mjs', koffi]]],
  ['gpu-task-header-and-model-transport', bundles(['llm-pi-ai']), [
    ['tools/patch-task-session.mjs', js('llm-pi-ai')], ['patch-local-model-fetch.mjs', js('llm-pi-ai')],
  ]],
  ['large-bash', bundles(['bash-local']), [['patch-large-bash.mjs', js('bash-local')]]],
  ['durable-compact', bundles(['command-compact']), [['patch-durable-compact.mjs', js('command-compact')]]],
  ['automatic-continuation', bundles(['agent-loop']), [['tools/patch-auto-continue.mjs', js('agent-loop')]]],
  ['inbox-admission', bundles(['agent-loop']), [['tools/patch-inbox-admission.mjs', js('agent-loop')]]],
  ['story-references', bundles(['skill-filesystem']), [['ui/patch-skill-references.mjs', '.']]],
  ['read-continuation', bundles(['tool-fs']), [['ui/patch-read-continuation.mjs', '.']]],
  ['compaction-presets', presets, [['ui/patch-compaction.mjs', '.']]],
  ['memory-compaction', bundles(['compaction-basic']), [['ui/patch-memory-compaction.mjs', js('compaction-basic')]]],
  ['archive-deletion', bundles(['agent-loop','session-persistence-jsonl','session-projection-cache','workspace']), [
    ['ui/patch-archive-delete.mjs', '.', '--backend-only'],
  ]],
  ['agent-loop-combined', bundles(['agent-loop','session-persistence-jsonl','session-projection-cache','workspace']), [
    ['tools/patch-auto-continue.mjs', js('agent-loop')], ['tools/patch-inbox-admission.mjs', js('agent-loop')],
    ['ui/patch-archive-delete.mjs', '.', '--backend-only'],
  ]],
];

function files(directory, prefix = '') {
  return readdirSync(directory,{withFileTypes:true}).flatMap(entry => {
    const rel = prefix + entry.name;
    return entry.isDirectory() ? files(join(directory,entry.name),rel+'/') : [rel];
  });
}
const sha = bytes => createHash('sha256').update(bytes).digest('hex');
const report = {target:dsh.version,node:process.versions.node,state:'anchor-probe-only-not-deployable',results:[]};
mkdirSync(out,{recursive:true});
for (const [name, paths, steps] of groups) {
  const stage = mkdtempSync(join(tmpdir(),'harness-alpha-patch-'));
  const missing = paths.filter(path => !existsSync(join(modules,path)));
  if (missing.length) {
    report.results.push({name,state:'upstream-path-missing',missing});
    continue;
  }
  const pre = {};
  for (const path of paths) {
    const source = join(modules,path);
    const dest = join(stage,path);
    pre[path] = sha(readFileSync(source));
    mkdirSync(dirname(dest),{recursive:true});
    copyFileSync(source,dest);
  }
  let blocker;
  for (const [script, path, ...flags] of steps) {
    const result = spawnSync(process.execPath,[join(input,script),join(stage,path),...flags],{encoding:'utf8',timeout:15000});
    if (result.status !== 0) {
      const diagnostic = (result.stderr ?? '').split('\n').find(line => /^(?:Error|TypeError|SyntaxError|Error \[)/.test(line));
      blocker = {script,diagnostic:diagnostic?.slice(0,220) ?? result.error?.code ?? 'patch command failed'};
      break;
    }
  }
  if (blocker) {
    report.results.push({name,state:'manual-port-required',...blocker});
    continue;
  }
  const changed = {};
  for (const path of files(stage)) {
    const source = join(stage,path);
    const after = sha(readFileSync(source));
    if (pre[path] === after) continue;
    if (/\.m?js$/.test(path)) {
      const check = spawnSync(process.execPath,['--check',source],{encoding:'utf8',timeout:15000});
      if (check.status !== 0) {
        blocker = {script:path,diagnostic:'JavaScript syntax check failed'};
        break;
      }
    }
    changed[path] = {before:pre[path] ?? null,after};
  }
  if (blocker) {
    report.results.push({name,state:'manual-port-required',...blocker});
    continue;
  }
  if (!Object.keys(changed).length) {
    report.results.push({name,state:'no-content-change-review'});
    continue;
  }
  for (const path of Object.keys(changed)) {
    const dest = join(out,'provisional',name,path);
    mkdirSync(dirname(dest),{recursive:true});
    copyFileSync(join(stage,path),dest);
  }
  report.results.push({name,state:'anchors-and-syntax-pass',changed});
}
writeFileSync(join(out,'runtime-anchor-report.json'),JSON.stringify(report,null,2)+'\n',{flag:'wx'});
for (const result of report.results) console.log([result.name, result.state, result.diagnostic ?? result.missing?.join(', ') ?? ''].join(' | '));
