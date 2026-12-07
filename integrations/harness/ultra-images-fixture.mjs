import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';

const png=await readFile('/fixture-image.png'), jobs=new Map(), retained=new Map(), lifecycle=[];
const models=[{name:'Krea2/fixtureFP8.safetensors'}];
createServer(async(req,res)=>{
  const path=new URL(req.url,'http://fixture').pathname;
  const json=value=>{res.setHeader('Content-Type','application/json');res.end(JSON.stringify(value));};
  let raw='';if(req.method==='POST')for await(const chunk of req)raw+=chunk;
  const body=raw?JSON.parse(raw):{};
  if(path==='/metrics')return json({generations:jobs.size,retained:retained.size,lifecycle});
  if(path==='/harness/task'){
    if(body.action==='begin')retained.set(body.taskId,body.sessionId);
    if(body.action==='end')retained.delete(body.taskId);
    if(body.action!=='touch')lifecycle.push('lease:'+body.action);return json({ok:true});
  }
  if(path==='/v1/catalog')return json({models,loras:[],options:[],companions:{}});
  if(path==='/v1/workflow')return json({source_ui_nodes:332,settings_blocks:50,typed_controls:341,blocks:[]});
  if(path==='/v1/plan')return json({executor_validated:true,gpu_acquired:false,state:'planned'});
  if(path==='/v1/resolution')return json({state:'resolved',gpu_acquired:false,base:{width:528,height:960},expected_output:{width:1056,height:1920}});
  if(path==='/v1/prompt-guide')return json({source:'promptassistant.EnhancementInstruction',workflow_mode:body.mode||'text',profile:'workflow-default',cfg:body.cfg??2,instruction:'Describe the intended result and preserve composition.',revision:'a'.repeat(64)});
  if(path==='/v1/jobs'&&req.method==='POST'){
    if(retained.size)return res.writeHead(409).end('Model lease was not released');
    const job={id:body.id,state:'completed',elapsed_seconds:2.5,outputs:[{index:0,width:1056,height:1920,megapixels:1.93359375,aspect_ratio:'11:20'}]};
    jobs.set(body.id,job);lifecycle.push('image');return json(job);
  }
  if(path.endsWith('/outputs/0')){res.setHeader('Content-Type','image/png');res.end(png);return;}
  if(/^\/v1\/jobs\/[a-f0-9-]{36}$/.test(path))return json(jobs.get(path.split('/').at(-1)));
  if(path==='/v1/models')return json({data:[{id:'fixture-model',object:'model',owned_by:'fixture'}]});
  if(path!=='/v1/chat/completions'||req.method!=='POST')return res.writeHead(404).end();
  if(![...retained.values()].includes(req.headers['x-ai-harness-session']))return res.writeHead(409).end('Text task is not retained');
  lifecycle.push('model');
  const count=body.messages.filter(message=>message.role==='tool').length;
  const args=count===0?{action:'prepare',request:{megapixels:.5,aspect_ratio:'9:16'}}:{action:'generate',request:{prompt:'A green ceramic vase on a table.',megapixels:.5,aspect_ratio:'9:16'}};
  const done=count>=2;
  const protocol=process.env.HARNESS_PROTOCOL_FIXTURE==='true';
  if(done&&!protocol)await new Promise(resolve=>setTimeout(resolve,6000));
  let content='Image delivery verification complete.';
  if(done&&protocol){
    const previous=[...body.messages].reverse().find(message=>message.role==='tool');
    const result=JSON.parse(previous.content);
    content+='\n<tool_code> present(files='+JSON.stringify([{path:result.files[0].path}])+') </tool_code>';
  }
  const delta=done?{role:'assistant',content}:{role:'assistant',tool_calls:[{index:0,id:`images-${count}`,type:'function',function:{name:'krea_ultra',arguments:JSON.stringify(args)}}]};
  res.writeHead(200,{'Content-Type':'text/event-stream'});
  if(protocol){
    const reasoning=text=>res.write(`data: ${JSON.stringify({id:'images-fixture',object:'chat.completion.chunk',created:1,model:body.model,choices:[{index:0,delta:{role:'assistant',reasoning_content:text},finish_reason:null}]})}\n\n`);
    reasoning('Synthetic reasoning for image delivery.\n\n');
    await new Promise(resolve=>setTimeout(resolve,done?5000:2500));
    reasoning('Synthetic reasoning remains available without executing textual tool code.\n\n');
    await new Promise(resolve=>setTimeout(resolve,done?2000:1500));
  }
  res.end(`data: ${JSON.stringify({id:'images-fixture',object:'chat.completion.chunk',created:1,model:body.model,choices:[{index:0,delta,finish_reason:done?'stop':'tool_calls'}]})}\n\ndata: [DONE]\n\n`);
}).listen(3099,'0.0.0.0');
