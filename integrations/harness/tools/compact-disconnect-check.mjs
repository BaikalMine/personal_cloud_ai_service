import { request,createServer } from 'node:http';
import { randomUUID } from 'node:crypto';
import { readFile,readdir } from 'node:fs/promises';
import { join } from 'node:path';
import { zstdDecompressSync } from 'node:zlib';
import assert from 'node:assert/strict';
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
let compact=false,started,modelCompleted=false;
const observed=new Promise(resolve=>started=resolve);
const fixture=createServer(async(req,res)=>{
 for await(const _ of req){}
 if(compact) {started();await sleep(1200)}
 res.writeHead(200,{'content-type':'text/event-stream'});
 const chunk={id:'fixture',object:'chat.completion.chunk',created:1,model:'fixture-model',choices:[{index:0,delta:{role:'assistant',content:compact?'Checkpoint: synthetic task remains to be verified. Keep the user requirements and actual results.':'Synthetic response complete.'},finish_reason:null}]};
 res.end(`data: ${JSON.stringify(chunk)}\n\ndata: ${JSON.stringify({...chunk,choices:[{index:0,delta:{},finish_reason:'stop'}]})}\n\ndata: [DONE]\n\n`);
 if(compact)modelCompleted=true;
});
await new Promise(r=>fixture.listen(8099,'127.0.0.1',r));
const origin=new URL(process.env.HARNESS_PUBLIC_URL);
const pairing=await fetch(`http://127.0.0.1:3082/session?host=${origin.host}`,{headers:{authorization:`Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`}});
const cookie=(await pairing.json()).cookie.split(';')[0];
function call(method,args){let req;const result=new Promise((resolve,reject)=>{
 req=request({hostname:'127.0.0.1',port:3080,path:`/api/${method}`,method:'POST',headers:{host:origin.host,origin:origin.origin,cookie,'content-type':'application/json'}},res=>{let raw='';res.setEncoding('utf8');res.on('data',c=>raw+=c);res.on('end',()=>{try{const body=JSON.parse(raw);assert.equal(body.result?.ok,true,raw);resolve(body.result.value)}catch(e){reject(e)}})});
 req.on('error',reject);req.end(JSON.stringify({type:'client-request',rpcId:randomUUID(),method,payload:{args}}));
 });return {result,abort:()=>req.destroy(Error('synthetic browser disconnect'))};}
async function events(root){const out=[];for(const e of await readdir(root,{withFileTypes:true})){const path=join(root,e.name);if(e.isDirectory())out.push(...await events(path));else if(e.name==='session.v4.jsonl.zstd'){
 const data=await readFile(path),magic=Buffer.from([0x28,0xb5,0x2f,0xfd]),starts=[];for(let at=data.indexOf(magic);at>=0;at=data.indexOf(magic,at+4))starts.push(at);
 for(let i=0;i<starts.length;i++){try{for(const line of zstdDecompressSync(data.subarray(starts[i],starts[i+1])).toString('utf8').split('\n').filter(Boolean)){const row=JSON.parse(line);if(row.type==='compaction/end')out.push(row)}}catch{}}
 }}return out;}
try{
 const sessionId='compact-disconnect-'+randomUUID();
 await call('session/create',{request:{sessionId,cwd:'/workspace'}}).result;
 for(let n=0;n<2;n++){
  await call('session/prompt',{request:{sessionId,requestId:randomUUID(),mode:'queue',content:[{type:'text',text:'Synthetic long task reference. '.repeat(600)}]}}).result;
  for(let i=0;i<100;i++){const list=await call('session/list',{_request:{}}).result;if(list.items.find(x=>x.sessionId===sessionId||x.id===sessionId)?.running===false)break;await sleep(100)}
 }
 const commandStart=Date.now();compact=true;
 const command=call('commands/execute',{agentId:sessionId,line:'/compact',submittedAttachments:[]});command.result.catch(()=>{});
 await Promise.race([observed,command.result.then(value=>{throw Error('compact returned before model: '+JSON.stringify(value))}),sleep(15000).then(()=>{throw Error('compaction did not reach synthetic model')})]);
 if(process.env.QA_CANCEL_MAINTENANCE==='true') await call('session/cancel',{request:{sessionId}}).result;
 else command.abort();
 let end;
 for(let i=0;i<100;i++){end=(await events('/data/dsh/sessions')).filter(x=>x.time>=commandStart).sort((a,b)=>a.time-b.time).at(-1);if(end)break;await sleep(100)}
 assert.ok(end,'compaction completion not persisted');
 if(process.env.QA_CANCEL_MAINTENANCE==='true'||process.env.QA_EXPECT_ABORT==='true') {
  assert.ok(end.data?.error,'explicit cancel/baseline disconnect must abort compact');
  console.log('PASS: compact cancellation persisted as expected; no real model/GPU.');
 } else {
  assert.equal(end.data?.error,undefined,JSON.stringify(end));assert.ok(modelCompleted);
  console.log('PASS: manual compact committed after browser disconnect; no GPU/model server involved.');
 }
}finally{fixture.close();fixture.closeAllConnections()}
