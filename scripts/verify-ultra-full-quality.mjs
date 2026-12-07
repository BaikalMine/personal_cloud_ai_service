import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { readFile, writeFile, mkdir } from 'node:fs/promises';
import { Context } from '/opt/harness/node_modules/@deepseek-ai/cordis/lib/index.js';
import { ToolRuntime } from '/opt/harness/node_modules/@deepseek-ai/dsh-tools/lib/index.js';
import { SystemPrompt } from '/opt/harness/node_modules/@deepseek-ai/dsh-system-prompt/lib/index.js';
import { SessionStore } from '/opt/harness/node_modules/@deepseek-ai/dsh-session/lib/index.js';
import { SessionProjectionRegistry } from '/opt/harness/node_modules/@deepseek-ai/dsh-session-projection/lib/index.js';
import { LocalFileSystem } from '/opt/harness/node_modules/@deepseek-ai/dsh-fs-local/lib/index.js';
import { WorkingDirectoryService } from '/opt/harness/node_modules/@deepseek-ai/dsh-working-directory/lib/index.js';
import { AgentRegistry } from '/opt/harness/node_modules/@deepseek-ai/dsh-agent/lib/index.js';
import { UserQuestionService } from '/opt/harness/node_modules/@deepseek-ai/dsh-user-questions/lib/index.js';
import { createScope, scopeTarget } from '/opt/harness/node_modules/@deepseek-ai/dsh-scope/lib/index.js';
import { createAssistantMessage } from '/opt/harness/node_modules/@deepseek-ai/dsh-llm/lib/index.js';
import { apply, inject } from '/opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs';

assert.equal(process.env.HARNESS_TASK_RETENTION,'true');
const models=JSON.parse(process.env.HARNESS_MODELS);
const model=models.find(item=>item.id.includes('gemma')&&item.id.includes('e4b'))?.id;
assert(model,'A configured small text model is required for neutral GPU handoff verification');
const ctx=new Context();new SystemPrompt(ctx,{});
const sessions=new SessionStore(ctx);new SessionProjectionRegistry(ctx);
new LocalFileSystem(ctx,{cwd:'/workspace',diffBasisMaxBytes:10<<20});new WorkingDirectoryService(ctx,{defaultDirectory:'/workspace'});
const agents=new AgentRegistry(ctx);new UserQuestionService(ctx);const tools=new ToolRuntime(ctx,{mode:'native'});
const session=sessions.prepare('ultra-full-quality-'+randomUUID(),{meta:{cwd:'/workspace'}});
const agent={id:session.id,session,options:{provider:'ollama-local',model}};
const scope=createScope(ctx,agent);agent.ctx=scope.ctx;
const detachSession=agent.ctx.sessions.enter(session),detach=agents.enter(agent,undefined);
agent.ctx.sessions.announce(session);
const signal=AbortSignal.timeout(12*60*1000),results=[],trace=[];
const sizeVerification=process.env.ULTRA_VERIFY_SIZE==='true';
let calls=0,step=0,questions=0,failure;
const keepAlive=setInterval(()=>{},1000);
ctx.on('user-questions/request',async request=>{
  questions++;
  const choice=request.questions[0].options.find(option=>option.description.toLowerCase().includes('krea2turbofp8'));
  assert(choice,'The installed FP8 Turbo model must be offered');
  return {answers:[{id:request.questions[0].id,selected:[choice.label]}]};
});
async function phase(name,extra={}){const value={phase:name,at:new Date().toISOString(),...extra};trace.push(value);console.log(JSON.stringify(value));}
async function tool(args){const value=await tools.execute({agent,name:'krea_ultra',callId:'quality-'+ ++calls,arguments:args,signal});assert.equal(value.isError,false,JSON.stringify(value));return JSON.parse(value.content[0].text);}
async function textProbe(){
  step++;session.append('step/start',{turn:1,step});
  const config=await agent.ctx.waterfall(scopeTarget(agent,agent),'agent/request',{agent,signal},async()=>({provider:'ollama-local',model}));
  assert.equal(config.model,model);
  const response=await fetch(process.env.HARNESS_MODEL_URL.replace(/\/$/,'')+'/chat/completions',{
    method:'POST',headers:{Authorization:'Bearer '+process.env.HARNESS_MODEL_KEY,'Content-Type':'application/json','X-AI-Harness-Session':session.id},
    body:JSON.stringify({model,messages:[{role:'user',content:'Reply with READY only.'}],max_tokens:128,reasoning_effort:'none',stream:false}),signal,
  });
  assert.equal(response.status,200,'Text GPU admission must resume after each image');
  const body=await response.json(),text=body.choices?.[0]?.message?.content;
  assert(text?.trim(),'Visible text response required');
  session.append('assistant/message',{turn:1,step,message:createAssistantMessage({content:[{type:'text',text}],source:{provider:'ollama-local',model}}),stream:[]},{surfaceOp:'append'});
  session.append('step/end',{turn:1,step});
  await phase('text_ready',{model});
}
try{
  await ctx.plugin({apply,inject});await agents.announce(agent,'startup');session.append('turn/start',{turn:1});
  const schema=await tool({action:'workflow',workflow_section:'all'});
  assert.equal(schema.source_ui_nodes,332);assert.equal(schema.typed_controls,341);assert.equal(schema.blocks.length,50);
  const guide=await tool({action:'prompt_guide',guide_mode:'text',guide_profile:'photographic',guide_cfg:2});
  assert.equal(guide.source,'promptassistant.EnhancementInstruction');
  if(sizeVerification){
    const defaults=await tool({action:'resolution',request:{}});
    assert.equal(defaults.aspect_ratio,'3:4');assert.equal(defaults.gpu_acquired,false);
    assert(defaults.base.width<defaults.base.height);
    const square=await tool({action:'resolution',request:{megapixels:1.9,aspect_ratio:'1:1'}});
    assert.equal(square.base.width,square.base.height);
    await phase('resolution_defaults_verified',{default_base:defaults.base});
  }
  await textProbe();
  const common={preset:'website',mode:'text',prompt:'Product photograph of a green ceramic vase beside a folded linen napkin on a gray table, soft natural window light, detailed ceramic glaze, clean commercial photograph, no text.',negative_prompt:'blurry, watermark, text, jpeg artifacts',...(!sizeVerification?{width:1024,height:1344}:{}),seed:42161,loras:[]};
  const variants=sizeVerification?[{name:'portrait',megapixels:.5,aspect_ratio:'9:16',detail:.34,upscale:2},{name:'landscape-4.27MP',megapixels:4.27,aspect_ratio:'16:9',detail:.34,upscale:1}]:[{name:'base',detail:0,upscale:1},{name:'detail',detail:.34,upscale:1},{name:'full',detail:.34,upscale:2}];
  for(const variant of variants){
    await phase('image_start',{variant:variant.name});
    const {name,...parameters}=variant;
    const expected=sizeVerification?await tool({action:'resolution',request:{megapixels:variant.megapixels,aspect_ratio:variant.aspect_ratio,upscale:variant.upscale}}):null;
    const job=await tool({action:'generate',request:{...common,...parameters}});
    assert.equal(job.state,'completed');assert.equal(job.execution_plan.executor_validated,true);
    const png=await readFile(job.files[0].path);
    const width=expected?.expected_output.width??common.width*variant.upscale,height=expected?.expected_output.height??common.height*variant.upscale;
    assert.equal(png.readUInt32BE(16),width);assert.equal(png.readUInt32BE(20),height);
    if(sizeVerification){
      assert.equal(job.files[0].width,width);assert.equal(job.files[0].height,height);
      assert.equal(job.files[0].megapixels,Math.round(width*height/(1024*1024)*1e6)/1e6);
      assert.equal(job.execution_plan.base.width,expected.base.width);
      const source=await tool({action:'resolution',request:{megapixels:1.9,aspect_ratio:'source',upscale:1},images:[job.files[0].path]});
      assert.equal(source.mode,'source');assert.equal(source.gpu_acquired,false);
      assert(Math.abs(source.base.width/source.base.height-width/height)<.02);
    }
    results.push({variant:variant.name,...job});
    await phase('image_completed',{variant:variant.name,id:job.id,elapsed_seconds:job.elapsed_seconds});
    await textProbe();
  }
  assert.equal(questions,1,'One human model selection per synthetic task');
}catch(error){failure=error;}
finally{
  try{await agent.ctx.parallel(scopeTarget(agent,agent),'agent/turn-stopping',{agent});}catch(error){failure??=error;}
  detach();detachSession();await scope.dispose();await ctx.fiber.dispose();clearInterval(keepAlive);
}
await mkdir('/workspace/generated',{recursive:true});
await writeFile(sizeVerification?'/workspace/generated/ultra-size-verification.json':'/workspace/generated/ultra-full-quality-r7.json',JSON.stringify({ok:!failure,error:failure?.message??null,trace,results},null,2));
await phase('done',{ok:!failure,jobs:results.map(x=>x.id)});
if(failure)throw failure;
