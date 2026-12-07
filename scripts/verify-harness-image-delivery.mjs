import assert from 'node:assert/strict';
import { randomUUID,createHash } from 'node:crypto';
import { mkdir,readFile,writeFile } from 'node:fs/promises';
import { Context } from '/opt/harness/node_modules/@deepseek-ai/cordis/lib/index.js';
import { ToolRuntime } from '/opt/harness/node_modules/@deepseek-ai/dsh-tools/lib/index.js';
import { SystemPrompt } from '/opt/harness/node_modules/@deepseek-ai/dsh-system-prompt/lib/index.js';
import { SessionStore } from '/opt/harness/node_modules/@deepseek-ai/dsh-session/lib/index.js';
import { SessionProjectionRegistry } from '/opt/harness/node_modules/@deepseek-ai/dsh-session-projection/lib/index.js';
import { LocalFileSystem } from '/opt/harness/node_modules/@deepseek-ai/dsh-fs-local/lib/index.js';
import { WorkingDirectoryService } from '/opt/harness/node_modules/@deepseek-ai/dsh-working-directory/lib/index.js';
import { AgentRegistry } from '/opt/harness/node_modules/@deepseek-ai/dsh-agent/lib/index.js';
import { UserQuestionService } from '/opt/harness/node_modules/@deepseek-ai/dsh-user-questions/lib/index.js';
import { createScope,scopeTarget } from '/opt/harness/node_modules/@deepseek-ai/dsh-scope/lib/index.js';
import { LlmRuntime,LlmAdapter,createAssistantMessage } from '/opt/harness/node_modules/@deepseek-ai/dsh-llm/lib/index.js';
import { z } from '/opt/harness/node_modules/zod/index.js';
import { apply,inject } from '/opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs';

const model=JSON.parse(process.env.HARNESS_MODELS).find(x=>x.id.includes('gemma')&&x.id.includes('e4b'))?.id;assert(model);
const cwd='/workspace/generated/verification/'+randomUUID();await mkdir(cwd,{recursive:true});
const ctx=new Context();new SystemPrompt(ctx,{});const sessions=new SessionStore(ctx),projections=new SessionProjectionRegistry(ctx);
projections.register({key:'turnBoundary',stateVersion:1,stateSchema:z.object({lastTurn:z.number(),openTurnStartSeq:z.number().nullable()}),init:()=>({lastTurn:1,openTurnStartSeq:0}),apply:state=>state});
new LocalFileSystem(ctx,{cwd,diffBasisMaxBytes:10<<20});new WorkingDirectoryService(ctx,{defaultDirectory:cwd});
const agents=new AgentRegistry(ctx);new UserQuestionService(ctx);const tools=new ToolRuntime(ctx,{mode:'native'}),llm=new LlmRuntime(ctx);
const session=sessions.prepare('delivery-probe-'+randomUUID(),{meta:{cwd}}),agent={id:session.id,session,options:{provider:'ollama-local',model}};
const scope=createScope(ctx,agent);agent.ctx=scope.ctx;const detachSession=agent.ctx.sessions.enter(session),detach=agents.enter(agent,undefined);agent.ctx.sessions.announce(session);
const signal=AbortSignal.timeout(8*60*1000),report={model,trace:[],deliveries:0},keepAlive=setInterval(()=>{},1000);let step=0,calls=0,failure;
const phase=(name,data={})=>{const row={phase:name,at:new Date().toISOString(),...data};report.trace.push(row);console.log(JSON.stringify(row));};
ctx.on('session/event',(_session,event)=>{if(event.type==='deliverables/presented')report.deliveries++;});
ctx.on('user-questions/request',async question=>{const choice=question.questions[0].options.find(x=>x.description.toLowerCase().includes('krea2turbofp8'));assert(choice);return{answers:[{id:question.questions[0].id,selected:[choice.label]}]};});
class DiagnosticTransport extends LlmAdapter{
  providerInfo(provider){return{id:provider,name:provider};}
  async resolveModel(provider,id){return{provider,id,name:id,reasoning:{efforts:[{id:'none',name:'No thinking'},{id:'low',name:'Low'}]}};}
  async *stream(options){
    const response=await fetch(process.env.HARNESS_MODEL_URL.replace(/\/$/,'')+'/chat/completions',{method:'POST',headers:{Authorization:'Bearer '+process.env.HARNESS_MODEL_KEY,'Content-Type':'application/json','X-AI-Harness-Session':options.sessionId},body:JSON.stringify({model:options.model,messages:options.messages.map(m=>({role:m.role,content:m.content.filter(b=>b.type==='text').map(b=>b.text).join('\n')})),max_tokens:options.maxTokens,reasoning_effort:options.reasoningEffort??'none',stream:false}),signal:options.signal});
    const body=await response.json();if(!response.ok)throw new Error(JSON.stringify({status:response.status,error:body.error}));
    const text=body.choices[0].message.content;
    yield{type:'block-start',index:0,blockType:'text'};yield{type:'text-delta',index:0,text};yield{type:'block-end',index:0,block:{type:'text',text}};yield{type:'finish',reason:{kind:'stop'}};
  }
}
llm.registerAdapter(['ollama-local'],new DiagnosticTransport());
async function tool(args){const value=await tools.execute({agent,name:'krea_ultra',callId:'delivery-'+ ++calls,arguments:args,signal});assert.equal(value.isError,false,JSON.stringify(value));return JSON.parse(value.content[0].text);}
async function text(compaction=false){
  const started=performance.now();step++;session.append('step/start',{turn:1,step});
  if(!compaction)await agent.ctx.waterfall(scopeTarget(agent,agent),'agent/request',{agent,signal},async()=>({provider:'ollama-local',model}));
  let output='';for await(const chunk of llm.stream({provider:'ollama-local',model,sessionId:session.id,maxTokens:256,...(compaction?{purpose:'compaction'}:{}),messages:[{role:'user',content:[{type:'text',text:compaction?'Summarize in one sentence: a neutral green vase image was generated, saved as PNG and verified.':'Reply with READY only.'}]}],signal})){
    if(chunk.type==='text-delta')output+=chunk.text;
    if(chunk.type==='finish'&&chunk.reason.kind!=='stop')throw new Error(JSON.stringify(chunk.reason));
  }
  assert(output.trim());session.append('assistant/message',{turn:1,step,message:createAssistantMessage({content:[{type:'text',text:output}],source:{provider:'ollama-local',model}}),stream:[]},{surfaceOp:'append'});session.append('step/end',{turn:1,step});
  phase(compaction?'compaction_gpu_reentry_ok':'text_ready',{seconds:(performance.now()-started)/1000});
}
try{
  await ctx.plugin({apply,inject});await agents.announce(agent,'startup');session.append('turn/start',{turn:1});
  const started=performance.now(),prepared=await tool({action:'prepare',guide_profile:'photographic',request:{megapixels:.5,aspect_ratio:'9:16',upscale:2}});
  assert.equal(prepared.state,'prepared');assert.equal(prepared.gpu_acquired,false);phase('prepared',{seconds:(performance.now()-started)/1000});
  await text();
  const result=await tool({action:'generate',request:{preset:'website',mode:'text',prompt:'Product photograph of a green ceramic vase beside a folded linen napkin on a gray table, soft natural window light, detailed ceramic glaze, clean commercial photograph, no text.',negative_prompt:'blurry, watermark, text, jpeg artifacts',seed:42161,megapixels:.5,aspect_ratio:'9:16',upscale:2,loras:[]}});
  assert.equal(result.state,'completed');assert(result.files[0].path.startsWith(cwd+'/generated/krea-ultra/'));assert.equal(result.saved_to_workspace,true);
  const bytes=await readFile(result.files[0].path);assert.equal(bytes.readUInt32BE(16),1056);assert.equal(bytes.readUInt32BE(20),1920);assert.equal(report.deliveries,1);
  report.image=result;phase('image_saved',{id:result.id,timings:result.timings,bytes:bytes.length});
  // No agent/request hook here: auxiliary compaction must reacquire the drained lease itself.
  await text(true);await text();
  const recovered=await tool({action:'retrieve',job_id:result.id});assert.equal(report.deliveries,2);
  assert.equal(createHash('sha256').update(await readFile(recovered.files[0].path)).digest('hex'),createHash('sha256').update(bytes).digest('hex'));
  phase('retrieve_verified');
}catch(error){failure=error;report.error=error.message;}
finally{
  try{await agent.ctx.parallel(scopeTarget(agent,agent),'agent/turn-stopping',{agent});}catch(error){failure??=error;}
  detach();detachSession();await scope.dispose();await ctx.fiber.dispose();clearInterval(keepAlive);
}
report.ok=!failure;await writeFile('/workspace/generated/harness-delivery-verification.json',JSON.stringify(report,null,2));phase('done',{ok:report.ok});if(failure)throw failure;
