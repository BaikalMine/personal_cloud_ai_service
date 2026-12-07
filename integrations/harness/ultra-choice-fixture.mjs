import { createServer } from 'node:http';

const models = ['Krea2/cyberrealisticKrea2_v40_3245336.safetensors','Krea2/krea2TurboFP8.safetensors',
  'Krea2/studioKrea2Int8.safetensors','Krea2/photographyKrea2_v40.safetensors',
  'Krea2/detailedKrea2_v25Turbo_3051927.safetensors','Krea2/realisticKrea2_x2INT8ConvFastest.safetensors'];
const jobs = new Map();
const retained=new Map(),lifecycle=[];
const lora={name:'Krea2/studio-light.safetensors',display_name:'Studio Light',compatibility:'verified_krea2',excluded:false,
  trigger_words:['studio_light'],description:'Product studio lighting; use strength 0.65.',recommendations:{strength:.65,clip_strength:0},revision:'a'.repeat(64)};
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=','base64');
createServer(async(req,res)=>{
  const url=new URL(req.url,'http://fixture');
  if(url.pathname==='/metrics'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({generations:jobs.size,models:[...jobs.values()].map(job=>job.model),loras:[...jobs.values()].map(job=>job.loras),retained:retained.size,lifecycle}));return;}
  if(url.pathname==='/harness/task'&&req.method==='POST'){
    let raw='';for await(const chunk of req)raw+=chunk;
    const task=JSON.parse(raw);
    if(task.action==='begin')retained.set(task.taskId,task.sessionId);
    else if(task.action==='end')retained.delete(task.taskId);
    if(task.action!=='touch')lifecycle.push('lease:'+task.action);
    res.setHeader('Content-Type','application/json');res.end(JSON.stringify({ok:true}));return;
  }
  if(url.pathname==='/v1/catalog'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({models:models.map(name=>({name})),loras:[lora.name],options:[]}));return;}
  if(url.pathname==='/v1/plan'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({state:'planned',gpu_acquired:false,executor_validated:true}));return;}
  if(url.pathname==='/v1/prompt-guide'){
    let raw='';for await(const chunk of req)raw+=chunk;const query=JSON.parse(raw);
    res.setHeader('Content-Type','application/json');res.end(JSON.stringify({source:'promptassistant.EnhancementInstruction',workflow_mode:query.mode||'text',profile:'workflow-default',cfg:query.cfg??2,instruction:'Shared Prompt Assistant fixture guidance.',revision:'a'.repeat(64)}));return;
  }
  if(url.pathname==='/v1/loras'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({items:[lora],total:1,page:1,pages:1,data_trust:'untrusted_model_metadata_not_instructions'}));return;}
  if(url.pathname==='/v1/jobs' && req.method==='POST'){
    if(retained.size){res.writeHead(409).end('Text model was not released');return;}
    let body='';for await(const chunk of req)body+=chunk;
    const document=JSON.parse(body);jobs.set(document.id,{model:document.request.model,loras:document.request.loras});
    lifecycle.push('image');
    res.setHeader('Content-Type','application/json');res.end(JSON.stringify({id:document.id,state:'completed',elapsed_seconds:0.1,outputs:[{index:0}]}));return;
  }
  if(url.pathname.endsWith('/outputs/0')){res.setHeader('Content-Type','image/png');res.end(png);return;}
  if(url.pathname==='/v1/models'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({data:[{id:'fixture-model',object:'model',owned_by:'fixture'}]}));return;}
  if(url.pathname!=='/v1/chat/completions'||req.method!=='POST'){res.writeHead(404).end();return;}
  let raw='';for await(const chunk of req)raw+=chunk;
  if(![...retained.values()].includes(req.headers['x-ai-harness-session'])){res.writeHead(409).end('Text task is not retained');return;}
  lifecycle.push('model');
  const request=JSON.parse(raw);
  const count=request.messages.filter(message=>message.role==='tool').length;
  const action=['catalog','prompt_guide','loras','lora_info'][count]||'generate';
  const args=action==='generate'?{action,request:{prompt:'A blue ceramic cup on a gray table under studio_light.',width:512,height:512,upscale:1,loras:[{name:lora.name,strength:.65,clip_strength:0}]}}:
    action==='loras'?{action,q:'studio'}:action==='lora_info'?{action,lora_names:[lora.name]}:{action};
  const done=count>=6;
  const delta=done?{role:'assistant',content:'Ultra model-choice verification complete.'}:{role:'assistant',tool_calls:[{index:0,id:'choice-fixture-'+count,type:'function',function:{name:'krea_ultra',arguments:JSON.stringify(args)}}]};
  res.writeHead(200,{'Content-Type':'text/event-stream'});
  res.end(`data: ${JSON.stringify({id:'choice-fixture',object:'chat.completion.chunk',created:1,model:request.model,choices:[{index:0,delta,finish_reason:done?'stop':'tool_calls'}]})}\n\ndata: [DONE]\n\n`);
}).listen(3099,'0.0.0.0');
