import {createServer} from 'node:http';
createServer(async(req,res)=>{
 if(req.url==='/v1/models'){res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({data:[{id:'fixture-model',object:'model',owned_by:'fixture'}]}));return;}
 if(req.url!=='/v1/chat/completions'){res.writeHead(404).end();return;}
 let raw='';for await(const chunk of req)raw+=chunk;
 const input=JSON.parse(raw),messages=input.messages||[],last=messages.findLastIndex(m=>m.role==='user'),result=messages.slice(last+1).findLast(m=>m.role==='tool');
 const delta=result?{role:'assistant',content:JSON.stringify(result.content).includes('Synthetic result')?'Search fixture success.':'Search fixture denied.'}:{role:'assistant',tool_calls:[{index:0,id:'fixture-search-call',type:'function',function:{name:'approved_web_search',arguments:JSON.stringify({query:'synthetic search example'})}}]};
 res.writeHead(200,{'content-type':'text/event-stream','cache-control':'no-store'}).end(`data: ${JSON.stringify({id:'search-fixture',object:'chat.completion.chunk',created:1,model:input.model,choices:[{index:0,delta,finish_reason:result?'stop':'tool_calls'}]})}\n\ndata: [DONE]\n\n`);
}).listen(3099,'0.0.0.0');
