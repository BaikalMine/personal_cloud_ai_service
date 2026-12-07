import { cp, mkdir, mkdtemp, readFile, readdir, writeFile } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { rc4Inputs, patchRc4Client } from '../ui/patch-ui-rc4.mjs';
import { reconcileUi022 } from '../ui/reconcile-ui-022.mjs';
import { rehashFrontend } from './rehash-frontend-assets.mjs';
import merge from './merge-native-ru-022.cjs';

const harness = dirname(dirname(fileURLToPath(import.meta.url)));
const artifacts = resolve(harness,'../../artifacts');
const src = join(harness,'ui');
const read = path => readFile(path,'utf8');
const origin = 'https://ai.neurodock.ru';
const hash = bytes => createHash('sha256').update(bytes).digest('hex');
async function files(root) {
  const found=[];
  async function visit(rel) {
    for (const entry of await readdir(join(root,rel),{withFileTypes:true})) {
      const path=(rel?rel+'/':'')+entry.name;
      if(entry.isDirectory()) await visit(path);
      else if(entry.isFile()) found.push(path);
      else throw new Error('Unexpected non-file in frontend: '+path);
    }
  }
  await visit('');
  return found.sort();
}
async function fingerprint(path) {
  try { return hash(await readFile(path)); } catch(e) { if(e.code==='ENOENT')return null; throw e; }
}
async function sparseOutput(stage, modules, overlay, removed) {
  const output=join(stage,'OUTPUT'), manifest={target:'0.2.2-rc.4',managedSettingsOrigins:[origin],
    base:'Pristine rc.4 node_modules plus the extracted deployed @ai-gateway/harness-ui package',files:{},remove:{}};
  for (const scope of ['@ai-gateway','@deepseek-ai']) {
    for (const path of await files(join(stage,scope))) {
      const rel=scope+'/'+path, file=join(stage,rel);
      const base=scope==='@ai-gateway'?join(overlay,path.slice('harness-ui/'.length)):join(modules,rel);
      const before=await fingerprint(base), after=await fingerprint(file);
      if(before===after)continue;
      const dest=join(output,rel);
      await mkdir(dirname(dest),{recursive:true});
      await cp(file,dest);
      if(await fingerprint(dest)!==after)throw new Error('Payload copy mismatch: '+rel);
      manifest.files[rel]={before,after};
    }
  }
  manifest.remove[removed]=await fingerprint(join(modules,removed));
  if (!manifest.remove[removed] || await fingerprint(join(stage,removed))) throw new Error('Unexpected obsolete frontend entry');
  await writeFile(join(stage,'overlay-manifest.json'),JSON.stringify(manifest,null,2)+'\n');
  return output;
}
// Consume frontend inputs only. The output is a build fixture, not a runtime tree.
export async function stageUiRc4(modules, overlay) {
  const stage = await mkdtemp(join(artifacts,'harness-ui-rc4-'));
  console.log('Frontend staging directory:', stage);
  const scope = join(stage,'@deepseek-ai'), ui = join(stage,'@ai-gateway/harness-ui');
  await mkdir(ui,{recursive:true});
  const inputs = ['client.template.js','mobile.css','files-client.js','workspace-upload-client.mjs','upload-meter.mjs','ultra-client-ui.js','assistant-format.mjs','assistant-client-ui.js','compact-feedback.mjs','chat-memory-summary.mjs','chat-memory-review-client.js','chat-memory-client.js','composer-layout.mjs','generated-image-path.mjs'];
  for (const n of [...inputs,...(await readdir(overlay)).filter(n=>/^ru-.*\.json$/.test(n))]) await cp(join(overlay,n),join(ui,n));
  for (const n of ['build.mjs','managed-settings.mjs']) await cp(join(src,n),join(ui,n));
  const patched = new Set();
  let removed;
  // The newer workspace return menu is not part of the deployed rc.1 overlay.
  const returnMenu=(await read(join(overlay,'mobile.css'))).includes('data-gateway-return-menu');
  for (const entry of await readdir(join(modules,'@deepseek-ai'),{withFileTypes:true})) {
    const name=entry.name, root=join(modules,'@deepseek-ai',name), dest=join(scope,name);
    let source;
    if (name!=='dsh-web-frontend') {
      try { source=await read(join(root,'lib/client.js')); } catch (e) { if(e.code==='ENOENT') continue; throw e; }
    }
    const manifest=JSON.parse(await read(join(root,'package.json')));
    if(manifest.version!=='0.2.2-rc.4'||manifest.name!=='@deepseek-ai/'+name) throw new Error('Unexpected package: '+name);
    await mkdir(join(dest,'lib'),{recursive:true});
    await cp(join(root,'package.json'),join(dest,'package.json'));
    if (name==='dsh-web-frontend') {
      const dist=join(dest,'dist'), assets=join(dist,'assets');
      await cp(join(root,'dist'),dist,{recursive:true});
      const entries=(await readdir(assets)).filter(n=>/^index-.*\.js$/.test(n));
      if(entries.length!==1) throw new Error('Expected a single web entry');
      const file=join(assets,entries[0]), output=patchRc4Client('web',await read(file));
      execFileSync(process.execPath,['--check','--input-type=module'],{input:output});
      await writeFile(file,output);
      await rehashFrontend(dist);
      removed='@deepseek-ai/dsh-web-frontend/dist/assets/'+entries[0];
      patched.add('web');
    } else {
      const key=name.slice('dsh-client-ui-'.length);
      if (name.startsWith('dsh-client-ui-') && Object.hasOwn(rc4Inputs,key)) {
        if(key!=='settings-account'||returnMenu) source=patchRc4Client(key,source);
        patched.add(key);
      }
      await writeFile(join(dest,'lib/client.js'),source);
    }
  }
  if (patched.size!==Object.keys(rc4Inputs).length) throw new Error('Missing required frontend inputs');
  await reconcileUi022(ui,stage);
  const locale=merge.applyMerge(stage,ui);
  execFileSync(process.execPath,[join(ui,'build.mjs')],{stdio:'inherit',env:{...process.env,
    HARNESS_NATIVE_MODULES_ROOT:stage,HARNESS_SETTINGS_CLIENT_PATH:join(scope,'dsh-client-ui-settings/lib/client.js'),
    HARNESS_MANAGED_SETTINGS_ORIGINS:origin}});
  execFileSync(process.execPath,['--check',join(ui,'client.js')]);
  const output=await sparseOutput(stage,modules,overlay,removed);
  return {stage,locale,output};
}

if (process.argv[1] && import.meta.url===pathToFileURL(process.argv[1]).href) {
  const [modules=join(artifacts,'harness-022-rc4-candidate/node_modules'),
    overlay=join(artifacts,'harness-022-rc4-audit/deployed/@ai-gateway/harness-ui')]=process.argv.slice(2);
  console.log(await stageUiRc4(modules,overlay));
}
