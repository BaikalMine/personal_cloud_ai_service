import { createServer } from 'node:http';
createServer(async (req,res)=>{
  if(req.url==='/v1/models'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({data:[{id:'fixture-model',object:'model',owned_by:'fixture'}]}));return;}
  if(req.url!=='/v1/chat/completions'||req.method!=='POST'){res.writeHead(404).end();return;}
  let raw='';for await(const chunk of req)raw+=chunk;
  const input=JSON.parse(raw), messages=input.messages||[], lastUser=messages.findLastIndex(m=>m.role==='user'), result=messages.slice(lastUser+1).findLast(m=>m.role==='tool');
  if(raw.includes('goal-context-fixture')) {
    const content=raw.includes('Current session goal state: none.')?'Goal context fixture ready.':'Goal context fixture missing.';
    res.writeHead(200,{'Content-Type':'text/event-stream','Cache-Control':'no-store'});
    res.end(`data: ${JSON.stringify({id:'goal-fixture',object:'chat.completion.chunk',created:1,model:input.model,choices:[{index:0,delta:{role:'assistant',content},finish_reason:'stop'}]})}\n\ndata: [DONE]\n\n`);return;
  }
  const remember=raw.lastIndexOf('memory-save-fixture')>raw.lastIndexOf('memory-recall-fixture');
  console.log('Synthetic request:', JSON.stringify({lastUser,hasSave:raw.includes('memory-save-fixture'),hasRecall:raw.includes('memory-recall-fixture'),roles:messages.map(m=>m.role)}));
  if (result) console.log('Synthetic tool result:', JSON.stringify(result.content));
  const delta=!raw.includes('memory-save-fixture')&&!raw.includes('memory-recall-fixture') ? {role:'assistant',content:'Fixture ready.'} : result ? {role:'assistant',content:JSON.stringify(result.content).includes(remember?'saved':'synthetic-memory-fact')?'Memory fixture success.':'Memory fixture missing.'} : {role:'assistant',tool_calls:[{index:0,id:'memory-fixture-call',type:'function',function:{name:'chat_memory',arguments:JSON.stringify(remember?{action:'remember',text:'synthetic-memory-fact'}:{action:'recall',query:'synthetic-memory-fact'})}}]};
  res.writeHead(200,{'Content-Type':'text/event-stream','Cache-Control':'no-store'});
  res.end(`data: ${JSON.stringify({id:'memory-fixture',object:'chat.completion.chunk',created:1,model:input.model,choices:[{index:0,delta,finish_reason:result||delta.content?'stop':'tool_calls'}]})}\n\ndata: [DONE]\n\n`);
}).listen(3099,'0.0.0.0');
