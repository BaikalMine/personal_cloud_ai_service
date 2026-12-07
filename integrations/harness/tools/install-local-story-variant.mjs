import assert from 'node:assert/strict';
import {readFile, readdir, lstat, mkdir, writeFile, rename, rm} from 'node:fs/promises';
import {join, dirname, resolve} from 'node:path';
import {createRequire} from 'node:module';
import {randomUUID, createHash} from 'node:crypto';
import {FileSystemSkillProvider} from '/opt/harness/node_modules/@deepseek-ai/dsh-skill-filesystem/lib/index.js';
const require=createRequire('/opt/harness/package.json');
const source=resolve(process.argv[2]);
const home=resolve(process.argv[3]);
const name='story-writing-local';
const names=['SKILL.md','references/erotic-writing.md','references/long-form.md','references/revision.md','references/story-craft.md','references/user-template.md'].sort();
async function snapshot(root,prefix=''){
  const entries=await readdir(root,{withFileTypes:true});const result={};
  for(const entry of entries){const p=join(root,entry.name);const s=await lstat(p);assert.ok(!s.isSymbolicLink());
    if(s.isDirectory())Object.assign(result,await snapshot(p,prefix+entry.name+'/'));
    else {assert.ok(s.isFile()&&s.nlink===1);result[prefix+entry.name]=await readFile(p);}}
  return result;
}
const files=await snapshot(source);assert.deepEqual(Object.keys(files).sort(),names);
for(const b of Object.values(files))assert.ok(new TextDecoder('utf-8',{fatal:true}).decode(b).trim().length>100);
const text=files['SKILL.md'].toString('utf8');
const match=text.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]+)$/);assert.ok(match);
const meta=require('yaml').parse(match[1]);assert.equal(meta.name,name);assert.equal(meta['disable-model-invocation'],true);assert.equal(meta['user-invocable'],true);
const refs=[...match[2].matchAll(/`(references\/[^`]+)`/g)].map(x=>x[1]);assert.deepEqual([...new Set(refs)].sort(),names.filter(x=>x!=='SKILL.md'));
await mkdir(join(home,'skills'),{recursive:true});
const original=join(home,'skills/story-writing');
const hash=async()=>{try{const f=await snapshot(original);return createHash('sha256').update(JSON.stringify(Object.keys(f).sort().map(k=>[k,f[k].toString('base64')]))).digest('hex');}catch(e){if(e.code==='ENOENT')return null;throw e;}};
const before=await hash();const target=join(home,'skills',name);
let exists=false;try{await lstat(target);exists=true;}catch(e){if(e.code!=='ENOENT')throw e;}
if(exists){assert.deepEqual(await snapshot(target),files,'Existing local variant differs; refusing overwrite');}
else {
  const stage=join(home,`.local-story-stage-${randomUUID()}`);await mkdir(stage,{mode:0o700});
  try{for(const [file,bytes]of Object.entries(files)){await mkdir(dirname(join(stage,file)),{recursive:true});await writeFile(join(stage,file),bytes,{flag:'wx',mode:0o600});}
    await rename(stage,target);
  }finally{await rm(stage,{recursive:true,force:true});}
}
const provider=new FileSystemSkillProvider({get(){},logger:{warn(){}}},{invalidate(){},signal:new AbortController().signal},{includeDefaultRoots:false,customSkillDirs:[join(home,'skills')],watch:false});
try{const listing=await provider.list({cwd:'/workspace'});const items=Array.isArray(listing)?listing:listing.candidates;
const candidate=items.find(x=>x.name===name);assert.ok(candidate);const loaded=await provider.get(candidate,{signal:new AbortController().signal});
assert.equal(loaded.invocation.modelInvocable,false);assert.equal(loaded.invocation.userInvocable,true);
assert.equal(await hash(),before);console.log(JSON.stringify({installed:true,name,files:names.length,manualOnly:true,originalUnchanged:true}));
}finally{await provider.dispose();}
