import { request, createServer } from 'node:http';
import { randomUUID } from 'node:crypto';
import assert from 'node:assert/strict';
const marker='SYNTHETIC_MEMORY_CHECK: prefer concise answers in Russian';
let seen=false;
const fixture=createServer(async(req,res)=>{
  let raw='';for await(const part of req)raw+=part;
  if(req.url.endsWith('/chat/completions')) {
    seen=raw.includes(marker);
    res.writeHead(200,{'content-type':'text/event-stream'});
    const chunk={id:'fixture',object:'chat.completion.chunk',created:1,model:'fixture-model',choices:[{index:0,delta:{role:'assistant',content:'Synthetic response.'},finish_reason:null}]};
    const end={...chunk,choices:[{index:0,delta:{},finish_reason:'stop'}]};
    res.end(`data: ${JSON.stringify(chunk)}\n\ndata: ${JSON.stringify(end)}\n\ndata: [DONE]\n\n`);
  } else {res.setHeader('content-type','application/json');res.end('{"data":[],"ok":true}')}
});
await new Promise(resolve=>fixture.listen(8099,'127.0.0.1',resolve));
const origin=new URL(process.env.HARNESS_PUBLIC_URL),host=process.env.HARNESS_BIND_HOST;
const pair=await fetch(`http://${host}:3082/session?host=${origin.host}`,{headers:{authorization:`Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`}});
const cookie=(await pair.json()).cookie.split(';')[0];
const rpc=(method,args)=>new Promise((resolve,reject)=>{
  const req=request({hostname:host,port:3080,path:`/api/${method}`,method:'POST',headers:{host:origin.host,origin:origin.origin,cookie,'content-type':'application/json'}},res=>{
    let text='';res.setEncoding('utf8');res.on('data',v=>text+=v);res.on('end',()=>{try{const b=JSON.parse(text);assert.equal(b.result?.ok,true,text);resolve(b.result.value)}catch(e){reject(e)}});
  });req.on('error',reject);req.end(JSON.stringify({type:'client-request',rpcId:randomUUID(),method,payload:{args}}));
});
try {
  const sessionId=`memory-new-chat-${randomUUID()}`;
  await rpc('session/create',{request:{sessionId,cwd:'/workspace'}});
  await rpc('session/prompt',{request:{sessionId,requestId:randomUUID(),mode:'queue',content:[{type:'text',text:'Reply with a brief acknowledgment.'}]}});
  for(let n=0;n<100&&!seen;n++) await new Promise(resolve=>setTimeout(resolve,100));
  assert.ok(seen,'saved runtime memory did not reach the new chat model context');
  console.log('PASS: memory from before restart reached a new chat model request. Synthetic model only; no GPU.');
} finally {fixture.close();fixture.closeAllConnections()}
