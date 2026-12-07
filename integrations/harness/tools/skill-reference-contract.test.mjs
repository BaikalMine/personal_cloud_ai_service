import assert from 'node:assert/strict';
import test from 'node:test';
import {mkdtemp,mkdir,writeFile,readFile,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join,resolve} from 'node:path';
import {FileSystemSkillProvider} from '/opt/harness/node_modules/@deepseek-ai/dsh-skill-filesystem/lib/index.js';
import {renderSkillContent} from '/opt/harness/node_modules/@deepseek-ai/dsh-skill/lib/index.js';

test('skill invocation exposes a base directory but does not inline reference bodies',async()=>{
  const root=await mkdtemp(join(tmpdir(),'skill-reference-contract-'));
  let provider;
  try{
    const skill=join(root,'skills/synthetic-reference');
    const workspace=join(root,'workspace');
    await mkdir(join(skill,'references'),{recursive:true});await mkdir(workspace);
    await writeFile(join(skill,'SKILL.md'),'---\nname: synthetic-reference\ndescription: Synthetic reference loading contract test.\n---\nRead `references/example.md` before answering.\n');
    const sentinel='SYNTHETIC_REFERENCE_BODY_7a3d';
    await writeFile(join(skill,'references/example.md'),sentinel);
    provider=new FileSystemSkillProvider({get(){},logger:{warn(){}}},{invalidate(){},signal:new AbortController().signal},{includeDefaultRoots:false,customSkillDirs:[join(root,'skills')],watch:false});
    const list=await provider.list({cwd:workspace});const entries=Array.isArray(list)?list:list.candidates;
    const candidate=entries.find(x=>x.name==='synthetic-reference');assert.ok(candidate);
    const loaded=await provider.get(candidate,{signal:new AbortController().signal});
    const rendered=renderSkillContent(loaded);
    assert.equal(rendered.includes(sentinel),false);
    assert.ok(rendered.includes(skill));assert.ok(rendered.includes('references/example.md'));
    assert.equal(await readFile(resolve(loaded.resourceBase.path,'references/example.md'),'utf8'),sentinel);
    await assert.rejects(readFile(resolve(workspace,'references/example.md')),{code:'ENOENT'});
  }finally{await provider?.dispose();await rm(root,{recursive:true,force:true});}
});
