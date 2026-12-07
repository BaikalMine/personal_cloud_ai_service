import assert from 'node:assert/strict';
import {mkdtemp} from 'node:fs/promises';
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

assert.equal(process.env.HARNESS_TASK_RETENTION, 'false');
const cwd=await mkdtemp('/tmp/relay-verify-');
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
const chatTitle='Synthetic Relay check';
ctx.sessionTitle.rename(agent.session,chatTitle);
await ctx.plugin(UserQuestionService);
ctx.on('user-questions/request',()=>{throw Error('Read-only check must not ask for model selection');});
let serial=0;
async function call(args) {
  assert.ok(['catalog','plan'].includes(args.action));
  const output=await runtime.execute({calls:[{type:'tool-call',id:'verify-'+ ++serial,name:'krea_ultra',arguments:JSON.stringify(args)}],agent,signal:AbortSignal.timeout(90000)});
  const result=output.results[0].result;
  assert.equal(result.isError,false,result.isError?JSON.stringify(result.content).slice(0,400):undefined);
  return JSON.parse(result.content[0].text);
}
const keepAlive=setInterval(()=>{},1000);
try {
  await ctx.plugin({apply,inject});
  const catalog=await call({action:'catalog'});
  assert.deepEqual(catalog.upscaler_options.map(x=>x.upscaler),['relay','none']);
  assert.deepEqual(catalog.upscaler_options[0].scales,[2,4]);
  const model=catalog.models.find(x=>x.name.toLowerCase().includes('krea2turbofp8')) ?? catalog.models[0];
  for(const scale of [1,2,4]){
    const request={model:model.name,prompt:'A blue ceramic cup on a neutral table.',width:768,height:1024,seed:42,...(scale===1?{}:{upscaler:'relay',relay_scale:scale})};
    const p=await call({action:'plan',request});
    assert.equal(p.executor_validated,true);assert.equal(p.gpu_acquired,false);
    assert.equal(p.upscaler,scale===1?'none':'relay');
    assert.equal(p.upscale,scale);
    assert.deepEqual([p.expected_output.width,p.expected_output.height],[768*scale,1024*scale]);
    assert.ok(!p.active_blocks.some(b=>b.id==='4046'));
    assert.equal(p.active_blocks.some(b=>b.id==='4150'),scale!==1);
    console.log('harness '+p.upscaler+' '+scale+'x: '+p.expected_output.width+'x'+p.expected_output.height+'; executor validated');
  }
} finally {
  detach();await ctx.fiber.dispose();clearInterval(keepAlive);
}
