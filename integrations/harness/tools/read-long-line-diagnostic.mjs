import assert from 'node:assert/strict';
import {apply} from '/opt/harness/node_modules/@deepseek-ai/dsh-tool-fs/lib/index.js';
const source='Synthetic paragraph. '.repeat(400)+'TAIL_SENTINEL';
let tool;
const ctx={
  tools:{register(value){tool=value;},get(){}},
  systemPrompt:{section(){},getSectionOrder(){return 1;}},
  fs:{async resolve(){return {displayPath:'/synthetic/story.md'};},async stat(){return {type:'file',size:source.length,version:'synthetic-v1'};},async readText(){return source;},processPath(){return '/synthetic/story.md';}},
  emit(){},
};
apply(ctx,{read:true,readImage:false,write:false,edit:false,readLimit:2000,readMaxLineLength:2000,readMaxBytes:51200,readStreamMinSize:10485760});
const args={file_path:'/synthetic/story.md'};
const value=await tool.execute(args,{signal:new AbortController().signal});
const output=tool.output.render(args,value)[0].text;
assert.equal(value.lines[0].text.includes('TAIL_SENTINEL'),false);
assert.ok(output.includes('End of file'));
console.log(JSON.stringify({synthetic:true,tailMissing:true,reportsEndOfFile:true,originalCharacters:source.length,returnedCharacters:value.lines[0].text.length}));
