import assert from 'node:assert/strict';
import {mkdir, readFile, writeFile} from 'node:fs/promises';
import {Context} from '/opt/harness/node_modules/@deepseek-ai/cordis/lib/index.js';
import {ToolRuntime} from '/opt/harness/node_modules/@deepseek-ai/dsh-tools/lib/index.js';
import {NativeToolExecutor} from '/opt/harness/node_modules/@deepseek-ai/dsh-tool-executor-native/lib/index.js';
import {LocalFileSystem} from '/opt/harness/node_modules/@deepseek-ai/dsh-fs-local/lib/index.js';
import {SystemPrompt} from '/opt/harness/node_modules/@deepseek-ai/dsh-system-prompt/lib/index.js';
import {SessionStore} from '/opt/harness/node_modules/@deepseek-ai/dsh-session/lib/index.js';
import {SessionProjectionRegistry} from '/opt/harness/node_modules/@deepseek-ai/dsh-session-projection/lib/index.js';
import {WorkingDirectoryService} from '/opt/harness/node_modules/@deepseek-ai/dsh-working-directory/lib/index.js';
import {AgentRegistry} from '/opt/harness/node_modules/@deepseek-ai/dsh-agent/lib/index.js';
import {UserQuestionService} from '/opt/harness/node_modules/@deepseek-ai/dsh-user-questions/lib/index.js';
import {SessionTitleService} from '/opt/harness/node_modules/@deepseek-ai/dsh-session-title/lib/index.js';
import {z} from '/opt/harness/node_modules/zod/index.js';
import {apply, inject} from '/opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs';
import {normalizeImageOutputName} from '/opt/harness/node_modules/@ai-gateway/harness-ui/image-filenames.mjs';

assert.equal(process.env.HARNESS_TASK_RETENTION, 'false');
const cwd='/probe-output';
await mkdir(cwd,{recursive:true});
const ctx=new Context();
new SystemPrompt(ctx,{});
const sessions=new SessionStore(ctx), projections=new SessionProjectionRegistry(ctx);
await projections.register({key:'turnBoundary',stateVersion:1,stateSchema:z.object({lastTurn:z.number(),openTurnStartSeq:z.number().nullable()}),init:()=>({lastTurn:1,openTurnStartSeq:0}),apply:state=>state});
new LocalFileSystem(ctx,{cwd,diffBasisMaxBytes:10<<20});
await ctx.plugin(WorkingDirectoryService,{defaultDirectory:cwd});
const runtime=new ToolRuntime(ctx,{mode:'native'});
runtime.setExecutor(new NativeToolExecutor(ctx));
const agent={ctx:new Context(),session:sessions.create('krea-v29-release-probe',{meta:{cwd}})};
agent.id=agent.session.id;
const agents=new AgentRegistry(ctx), detach=agents.enter(agent,undefined);
await ctx.plugin(SessionTitleService,{fallbackMaxWords:8,fallbackMaxBytes:80,maxTitleBytes:512});
const chatTitle=process.env.IMAGE_CHAT_TITLE || 'Ceramic studio chat';
ctx.sessionTitle.rename(agent.session,chatTitle);
await ctx.plugin(UserQuestionService);
let questions=0;
ctx.on('user-questions/request',async request=>{
  questions++;
  const option=request.questions[0].options.find(item=>item.description.toLowerCase().includes('krea2turbofp8'));
  assert(option);
  return {answers:[{id:request.questions[0].id,selected:[option.label]}]};
});
let seq=0;
async function call(arguments_){
  const output=await runtime.execute({calls:[{type:'tool-call',id:'probe-'+ ++seq,name:'krea_ultra',arguments:JSON.stringify(arguments_)}],agent,signal:AbortSignal.timeout(600000)});
  const value=output.results[0].result;
  assert.equal(value.isError,false,JSON.stringify(value));
  return JSON.parse(value.content[0].text);
}
const keepAlive=setInterval(()=>{},1000);
try{
  await ctx.plugin({apply,inject});
  const workflow=await call({action:'workflow',workflow_section:'all'});
  assert.equal(workflow.source_ui_nodes,334);
  assert.equal(workflow.typed_controls,348);
  const prepared=await call({action:'prepare',request:{megapixels:.25,aspect_ratio:'1:1',upscaler:'relay',relay_scale:2}});
  assert.equal(prepared.state,'prepared');
  assert.equal(prepared.prompt_guide.source,'promptassistant.EnhancementInstruction');
  const job=await call({action:'generate',request:{prompt:'Realistic studio photograph of a cobalt blue ceramic vase with a white flower on an oak table, soft natural daylight, neutral background.',negative_prompt:'anime, drawing, watermark, blurry',megapixels:.25,aspect_ratio:'1:1',steps:8,seed:294101,upscaler:'relay',relay_scale:2,text_encoder:'qwen3vl_4b_bf16.safetensors',vae:'krea2RealVae_v10.safetensors'}});
  assert.equal(job.state,'completed');
  assert.equal(job.execution_plan.executor_validated,true);
  assert.equal(questions,1);
  const png=await readFile(job.files[0].path);
  assert.equal(png.readUInt32BE(16),1024);
  assert.equal(png.readUInt32BE(20),1024);
  assert.equal(job.files[0].file_name,normalizeImageOutputName(chatTitle)+'--1.png');
  assert.equal(job.parameters.output_name,normalizeImageOutputName(chatTitle));
  ctx.sessionTitle.rename(agent.session,'Renamed after image generation');
  const recovered=await call({action:'retrieve',job_id:job.id});
  assert.equal(recovered.files[0].path,job.files[0].path);
  assert.deepEqual(await readFile(recovered.files[0].path),png);
  await writeFile(cwd+'/tool-receipt.json',JSON.stringify({passed:true,job,questions,source_nodes:workflow.source_ui_nodes,retrieval_reused_path:true,naming_source:'session-title',expected_title_stem:normalizeImageOutputName(chatTitle)},null,2));
  console.log(JSON.stringify({passed:true,id:job.id,files:job.files,questions,automatically_presented:job.automatically_presented}));
}finally{
  detach();
  await ctx.fiber.dispose();
  clearInterval(keepAlive);
}
