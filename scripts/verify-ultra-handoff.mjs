import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { mkdir, readFile, rename, writeFile } from 'node:fs/promises';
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
const real=process.env.ULTRA_HANDOFF_VERIFY_REAL==='true';
const installedModels=JSON.parse(process.env.HARNESS_MODELS);
const model=process.env.ULTRA_HANDOFF_MODEL??installedModels.find(item=>item.id.includes('27b-q6'))?.id;
assert(installedModels.some(item=>item.id===model),'Verification must use an installed text model');
const ctx=new Context();new SystemPrompt(ctx,{});
const sessions=new SessionStore(ctx);new SessionProjectionRegistry(ctx);
new LocalFileSystem(ctx,{cwd:'/workspace',diffBasisMaxBytes:10<<20});new WorkingDirectoryService(ctx,{defaultDirectory:'/workspace'});
const agents=new AgentRegistry(ctx);new UserQuestionService(ctx);
const tools=new ToolRuntime(ctx,{mode:'native'});
const session=sessions.prepare('ultra-handoff-verification-'+randomUUID(),{meta:{cwd:'/workspace'}});
const agent={id:session.id,session,options:{provider:'ollama-local',model}};
const scope=createScope(ctx,agent);agent.ctx=scope.ctx;
const detachSession=agent.ctx.sessions.enter(session),detach=agents.enter(agent,undefined),trace=[];
agent.ctx.sessions.announce(session);
let scopedEvents=0;
agent.ctx.on('session/event',(current)=>{if(current===session)scopedEvents++;});
const signal=AbortSignal.timeout(10*60*1000);
const pause=ms=>new Promise(resolve=>setTimeout(resolve,ms));
await mkdir('/workspace/generated',{recursive:true});
async function phase(name,values={}){
  const value={phase:name,at:new Date().toISOString(),...values};trace.push(value);
  const file='/workspace/generated/krea-ultra-handoff-phase.json';
  await writeFile(file+'.tmp',JSON.stringify(value));await rename(file+'.tmp',file);
  console.log(JSON.stringify(value));
}
let questions=0,imageModel,call=0,step=0,job,failure,lora,guide;
const nativeFetch=globalThis.fetch;
globalThis.fetch=async(url,options)=>{
  const path=new URL(url).pathname;
  if(real&&path==='/v1/jobs'&&options?.method==='POST'){
    await phase('image_dispatch');await pause(4000);
    const response=await nativeFetch(url,options);
    if(response.ok)await phase('image_running',{id:JSON.parse(options.body).id});
    return response;
  }
  return nativeFetch(url,options);
};
ctx.on('user-questions/request',async request=>{
  questions++;
  const option=request.questions[0].options.find(option=>option.description.toLowerCase().includes('krea2turbofp8'));
  assert(option,'Installed FP8 Turbo must be offered');
  assert.equal(request.agent,agent);
  await phase('model_choice',{choices:request.questions[0].options.length});
  return {answers:[{id:request.questions[0].id,selected:[option.label]}]};
});
async function dispatch(args){
  const result=await tools.execute({agent,name:'krea_ultra',callId:'handoff-'+ ++call,arguments:args,signal});
  assert.equal(result.isError,false,JSON.stringify(result));return JSON.parse(result.content[0].text);
}
async function modelProbe(label){
  step++;session.append('step/start',{turn:1,step});
  const config=await agent.ctx.waterfall(scopeTarget(agent,agent),'agent/request',{agent,signal},async()=>({provider:'ollama-local',model}));
  assert.equal(config.model,model);
  const response=await nativeFetch(process.env.HARNESS_MODEL_URL.replace(/\/$/,'')+'/chat/completions',{
    method:'POST',headers:{Authorization:'Bearer '+process.env.HARNESS_MODEL_KEY,'Content-Type':'application/json','X-AI-Harness-Session':session.id},
    body:JSON.stringify({model,messages:[{role:'user',content:label==='text_loaded_before'?'Reply with READY only.':'An image generation tool completed successfully. Reply in Russian in one short sentence that the image is ready.'}],max_tokens:512,reasoning_effort:'none',stream:false}),signal,
  });
  if(!response.ok)throw new Error('Text model HTTP '+response.status+': '+(await response.text()).slice(0,300));
  const result=await response.json();
  assert(result.choices?.length);
  const text=result.choices[0].message.content||'';
  assert(text.trim(),'Text model must return visible content, not only reasoning');
  await phase(label,{model,tokens:result.usage?.completion_tokens||0});
  session.append('assistant/message',{turn:1,step,message:createAssistantMessage({content:[{type:'text',text}],source:{provider:'ollama-local',model}}),stream:[]},{surfaceOp:'append'});
  await pause(12000);
  session.append('step/end',{turn:1,step});
}
const keepAlive=setInterval(()=>{},1000);
try{
  await ctx.plugin({apply,inject});await agents.announce(agent,'startup');session.append('turn/start',{turn:1});
  assert(scopedEvents>0,'Session events must use the real agent scope');
  await phase('ready');
  if(real){
    guide=await dispatch({action:'prompt_guide',guide_mode:'text',guide_profile:'photographic',guide_cfg:2});
    assert.equal(guide.source,'promptassistant.EnhancementInstruction');
    assert(guide.instruction.length>100);
    const found=await dispatch({action:'loras',q:'snapshot'});
    const match=found.items.find(item=>item.name.toLowerCase().includes('realisticsnapshotkrea2'));
    assert(match,'Installed Krea2 Snapshot LoRA must be discoverable');
    const detail=await dispatch({action:'lora_info',lora_names:[match.name]});
    lora=detail.items[0];
    assert.equal(lora.compatibility,'verified_krea2');
    assert.match(lora.version_description,/1\.5/);
    await modelProbe('text_loaded_before');
    const selection=await dispatch({action:'select_model'});assert.equal(selection.state,'model_selected');imageModel=selection.model;
    const adapters=[{name:lora.name,strength:1.5,clip_strength:1.5}];
    job=await dispatch({action:'generate',request:{prompt:'A casual smartphone photograph of a white ceramic teapot on a gray kitchen table beside a window, natural daylight, realistic glaze, subtle imperfections, candid everyday composition, no text.',negative_prompt:'blurry, watermark, text',cfg:2,width:512,height:512,seed:1610,upscale:1,loras:adapters}});
    assert.equal(job.state,'completed');assert.equal(questions,1);
    assert.equal(job.applied_loras.length,1);
    assert.equal(job.applied_loras[0].name,lora.name);
    assert.equal(job.applied_loras[0].strength,1.5);
    assert.equal(job.applied_loras[0].clip_strength,1.5);
    const png=await readFile(job.files[0].path);assert.equal(png.readUInt32BE(16),512);assert.equal(png.readUInt32BE(20),512);
    const history=await dispatch({action:'history',job_id:job.id});assert.equal(history.parameters.model,imageModel);
    assert.deepEqual(history.request.loras,adapters);
    await phase('image_unloaded',{id:job.id,image_model:imageModel});await pause(5000);
    await modelProbe('text_loaded_after');
    await phase('result_delivered',{id:job.id});
  }
}catch(error){failure=error;}
finally{
  try{await agent.ctx.parallel(scopeTarget(agent,agent),'agent/turn-stopping',{agent});}
  catch(error){failure??=error;}
  detach();detachSession();await scope.dispose();await ctx.fiber.dispose();globalThis.fetch=nativeFetch;clearInterval(keepAlive);
}
await phase('done',{ok:!failure,...job?{id:job.id}: {}});
await writeFile('/workspace/generated/krea-ultra-handoff-verification.json',JSON.stringify({ok:!failure,failure:failure?.message??null,trace,job_id:job?.id??null,prompt_guide:guide?{source:guide.source,revision:guide.revision}:null,lora:lora?{name:lora.name,version_name:lora.version_name,revision:lora.revision,strength:1.5,clip_strength:1.5}:null},null,2));
if(failure)throw failure;
