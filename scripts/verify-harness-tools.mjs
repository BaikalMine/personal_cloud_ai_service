import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { mkdir,writeFile } from 'node:fs/promises';
import { Context } from '/opt/harness/node_modules/@deepseek-ai/cordis/lib/index.js';
import { ToolRuntime,defineTool } from '/opt/harness/node_modules/@deepseek-ai/dsh-tools/lib/index.js';
import { SystemPrompt } from '/opt/harness/node_modules/@deepseek-ai/dsh-system-prompt/lib/index.js';
import { createHarnessLease,taskEndpoint } from '/opt/harness/node_modules/@ai-gateway/harness-ui/task-lease.mjs';

const model=JSON.parse(process.env.HARNESS_MODELS).find(x=>x.id.includes('gemma')&&x.id.includes('e4b'))?.id;
assert(model,'Configured E4B model required');
const sessionId='e4b-tools-'+randomUUID(),signal=AbortSignal.timeout(5*60*1000),report={model,cases:[]};
const lease=createHarnessLease({sessionId,endpoint:taskEndpoint(process.env.HARNESS_MODEL_URL),key:process.env.HARNESS_MODEL_KEY});
const ctx=new Context();new SystemPrompt(ctx,{});const runtime=new ToolRuntime(ctx,{mode:'native'});
ctx.tools.register(defineTool({name:'probe_add',description:'Add two integers for the verification task.',parameters:{a:{type:'integer',required:true},b:{type:'integer',required:true}},output:{schema:{type:'object',additionalProperties:false,properties:{sum:{type:'integer',required:true}}},render:(_args,result)=>[{type:'text',text:JSON.stringify(result)}]},execute:args=>({sum:args.a+args.b})}));
const tools=[{type:'function',function:{name:'probe_add',description:'Add two integers and return their sum.',parameters:{type:'object',properties:{a:{type:'integer'},b:{type:'integer'}},required:['a','b'],additionalProperties:false}}}];
async function call(messages,effort){
  const started=performance.now();await lease.ensure(signal);
  const response=await fetch(process.env.HARNESS_MODEL_URL.replace(/\/$/,'')+'/chat/completions',{method:'POST',headers:{Authorization:'Bearer '+process.env.HARNESS_MODEL_KEY,'Content-Type':'application/json','X-AI-Harness-Session':sessionId},body:JSON.stringify({model,messages,tools,max_tokens:1024,temperature:0,stream:false,...(effort?{reasoning_effort:effort}:{})}),signal});
  const body=await response.json();if(!response.ok)throw new Error(JSON.stringify({status:response.status,error:body.error}));
  return{message:body.choices[0].message,usage:body.usage,seconds:(performance.now()-started)/1000};
}
try{
  for(const effort of ['none','low']){
    const messages=[{role:'system',content:'Use the supplied tool when the user requests a calculation. Do not simulate or invent tool results.'},{role:'user',content:'Use probe_add to calculate 19 plus 23, then report the result.'}];
    const first=await call(messages,effort),calls=first.message.tool_calls||[];let final;
    if(calls.length){
      messages.push(first.message);
      for(const call of calls){assert.equal(call.function.name,'probe_add');const result=await runtime.execute({name:call.function.name,callId:call.id,arguments:JSON.parse(call.function.arguments),signal});assert.equal(result.isError,false);messages.push({role:'tool',tool_call_id:call.id,content:result.content[0].text});}
      final=await call(messages,effort);
    }
    const result={effort,tool_calls:calls.map(x=>({name:x.function.name,arguments:JSON.parse(x.function.arguments)})),first_seconds:first.seconds,first_usage:first.usage,final_seconds:final?.seconds,final_text:final?.message.content,no_tool_text:calls.length?undefined:first.message.content,ok:calls.length===1&&/42/.test(final?.message.content||'')};
    report.cases.push(result);console.log(JSON.stringify(result));
  }
}catch(error){report.error=error.message;throw error;}
finally{await lease.release();await ctx.fiber.dispose();await mkdir('/workspace/generated',{recursive:true});await writeFile('/workspace/generated/e4b-tools-verification.json',JSON.stringify(report,null,2));}
