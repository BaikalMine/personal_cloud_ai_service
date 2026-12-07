import test from 'node:test';
import assert from 'node:assert/strict';
import {apply} from '/opt/harness/node_modules/@deepseek-ai/dsh-tool-fs/lib/index.js';

function setup(source,stream=false) {
  let tool,observed=0,resolved=0;
  const ctx={
    tools:{register(value){tool=value;},get(){}},systemPrompt:{section(){},getSectionOrder(){return 1;}},
    fs:{
      async resolve(path){assert.equal(path,'/synthetic/story.md');resolved++;return {displayPath:path};},
      async stat(){return {type:'file',size:stream?20000000:Buffer.byteLength(source),version:'fixture-v1'};},
      async readText(){assert.equal(stream,false);return source;},
      async *streamText(){for(let i=0;i<source.length;i+=97)yield source.slice(i,i+97);},
      processPath(target){return target.displayPath;},
    },emit(event){assert.equal(event,'fs/observed');observed++;},
  };
  apply(ctx,{read:true,readImage:false,write:false,edit:false,readLimit:2000,readMaxLineLength:2000,readMaxBytes:51200,readStreamMinSize:10485760});
  return {tool,ctx,counts:()=>({resolved,observed})};
}
for(const stream of [false,true]) test(`registered read tool recovers long paragraphs (${stream?'stream':'whole-file'})`,async()=>{
  const source='Synthetic paragraph. '.repeat(400)+'TAIL_SENTINEL';
  const {tool,counts}=setup(source,stream);let result='',calls=0;
  let args={file_path:'/synthetic/story.md'};
  do {
    assert.ok(++calls<10);
    const value=await tool.execute(args,{signal:new AbortController().signal});
    const rendered=tool.output.render(args,value);
    assert.ok(JSON.stringify(tool.output.schema).includes('nextColumnOffset'));
    assert.ok(JSON.stringify(tool.parameters).includes('column_offset'));
    result+=value.lines[0].text;
    const presentation=tool.presentResult(args,{content:rendered,meta:tool.output.presentationMeta(args,value),isError:false});
    assert.ok(presentation);
    if(value.complete){assert.ok(rendered[0].text.includes('End of file'));break;}
    assert.ok(rendered[0].text.includes('PARTIAL READ'));assert.ok(!rendered[0].text.includes('End of file'));
    args={...args,offset:value.nextOffset,column_offset:value.nextColumnOffset};
  }while(true);
  assert.equal(result,source);assert.deepEqual(counts(),{resolved:calls,observed:calls});
});
test('filesystem denial is preserved and no successful observation is emitted',async()=>{
  const {tool,ctx,counts}=setup('');
  ctx.fs.resolve=async()=>{throw new Error('FS_SANDBOX_DENIED');};
  await assert.rejects(tool.execute({file_path:'/synthetic/story.md'},{signal:new AbortController().signal}),/FS_SANDBOX_DENIED/);
  assert.equal(counts().observed,0);
});
test('invalid continuation does not emit a successful observation',async()=>{
  const {tool,counts}=setup('abc');
  await assert.rejects(tool.execute({file_path:'/synthetic/story.md',column_offset:99},{signal:new AbortController().signal}));
  assert.equal(counts().observed,0);
});
