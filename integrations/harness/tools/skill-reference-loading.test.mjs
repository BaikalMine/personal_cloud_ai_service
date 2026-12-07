import assert from 'node:assert/strict';
import test from 'node:test';
import {mkdtemp,mkdir,writeFile,readFile,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {FileSystemSkillProvider} from '/opt/harness/node_modules/@deepseek-ai/dsh-skill-filesystem/lib/index.js';
import {renderSkillContent} from '/opt/harness/node_modules/@deepseek-ai/dsh-skill/lib/index.js';

function providerFor(root) {
  return new FileSystemSkillProvider({get(){},logger:{warn(){}}},{invalidate(){},signal:new AbortController().signal},{includeDefaultRoots:false,customSkillDirs:[root],watch:false});
}

test('real provider and renderer include full references for both invocation variants', async()=>{
  const root=await mkdtemp(join(tmpdir(),'story-reference-integration-'));
  const provider=providerFor(root);
  try {
    for (const name of ['story-writing','story-writing-local']) {
      const dir=join(root,name);
      await mkdir(join(dir,'references'),{recursive:true});
      await writeFile(join(dir,'SKILL.md'),`---\nname: ${name}\ndescription: Synthetic skill for testing.\ndisable-model-invocation: ${name.endsWith('-local')}\nuser-invocable: true\n---\nRead \`references/example.md\`.\n`);
      const body='Synthetic reference.\n'.repeat(4000)+'END_OF_COMPLETE_REFERENCE';
      await writeFile(join(dir,'references/example.md'),body);
      const list=await provider.list({cwd:root});
      const candidate=(Array.isArray(list)?list:list.candidates).find(x=>x.name===name);
      assert.ok(candidate);
      const loaded=await provider.get(candidate,{signal:new AbortController().signal});
      assert.equal(loaded.invocation.userInvocable,true);
      assert.equal(loaded.invocation.modelInvocable,!name.endsWith('-local'));
      assert.ok(renderSkillContent(loaded).includes(body));
      assert.ok(loaded.content.includes('"complete":true'));
    }
  } finally {await provider.dispose();await rm(root,{recursive:true,force:true});}
});

test('installed source skills include every declared reference without exposing text',async()=>{
  const root='/skill-fixtures';
  const provider=providerFor(root);
  try {
    const list=await provider.list({cwd:'/tmp'});
    for (const name of ['story-writing','story-writing-local']) {
      const candidate=(Array.isArray(list)?list:list.candidates).find(x=>x.name===name);
      assert.ok(candidate,`Missing ${name}`);
      const loaded=await provider.get(candidate,{signal:new AbortController().signal});
      assert.equal(loaded.invocation.userInvocable,true);
      assert.equal(loaded.invocation.modelInvocable,!name.endsWith('-local'));
      const receipt=loaded.content.split('\n').find(line=>line.startsWith('{"complete":true,"totalBytes":'));
      const manifest=JSON.parse(receipt);
      assert.ok(manifest.files.length>=4);
      for (const ref of manifest.files) {
        const body=await readFile(join(root,name,ref.file),'utf8');
        assert.equal(Buffer.byteLength(body),ref.bytes);
        assert.ok(loaded.content.includes(body));
      }
      console.log(JSON.stringify({skill:name,files:manifest.files.length,bytes:manifest.totalBytes,complete:true}));
    }
  } finally {await provider.dispose();}
});
