import {randomUUID} from 'node:crypto';
import {request as httpRequest} from 'node:http';
import {networkInterfaces} from 'node:os';
import {setTimeout as delay} from 'node:timers/promises';

if (process.argv[2] !== '--execute' || process.argv.length !== 3) throw Error('Explicit --execute required');
if (process.env.HARNESS_USER_MODE === 'true') throw Error('Requires the admin Harness container');
const model = 'huihui_ai/gemma-4-abliterated:e4b';
if (!JSON.parse(process.env.HARNESS_MODELS ?? '[]').some(item => item.id === model)) throw Error('Synthetic test model is unavailable');
const sessionId = 'qa-memory-neighbors-' + randomUUID();
const origin = new URL(process.env.HARNESS_PUBLIC_URL);
const host = Object.values(networkInterfaces()).flat().find(item=>item?.family==='IPv4'&&!item.internal)?.address;
if (!host) throw Error('Missing admin network');
const auth = await fetch('http://'+host+':3082/session?host='+encodeURIComponent(origin.host),{
  headers:{Authorization:'Bearer '+process.env.HARNESS_BOOTSTRAP_KEY},redirect:'error',signal:AbortSignal.timeout(10000),
});
if (!auth.ok) throw Error('Admin bootstrap failed');
const headers = {Host:origin.host,Origin:origin.origin,Cookie:(await auth.json()).cookie.split(';')[0],
  'Content-Type':'application/json'};

async function post(path, body) {
  return new Promise((resolve,reject)=>{
    const req = httpRequest({hostname:host,port:3080,path,method:'POST',headers},res=>{
      if (res.statusCode!==200) {
        res.resume();
        reject(Error('Harness test request returned HTTP '+res.statusCode));
        return;
      }
      let text='';
      res.setEncoding('utf8');
      res.on('data',chunk=>{text+=chunk;if(text.length>4*1024*1024)req.destroy(Error('Test response exceeds limit'));});
      res.on('error',reject);
      res.on('end',()=>{try{resolve(JSON.parse(text))}catch{reject(Error('Invalid test response'));}});
    });
    req.setTimeout(20000,()=>req.destroy(Error('Harness test request timed out')));
    req.on('error',reject);
    req.end(JSON.stringify(body));
  });
}
async function rpc(method,args) {
  const {result} = await post('/api/'+method,{type:'client-request',rpcId:randomUUID(),method,payload:{args}});
  if (result?.ok!==true) throw Error(method+' rejected');
  return result.value;
}
const request = fields=>({request:{sessionId,...fields}});
async function memory(action,fields={}) {
  const result=await post('/api/gateway-chat-memory/manage',{action,sessionId,...fields});
  if(result.ok!==true) throw Error('Test memory '+action+' rejected');
  return result.value;
}
async function assertIdle() {
  const {items}=await rpc('session/list',{_request:{}});
  if(items.some(item=>item.running)) throw Error('An active Harness chat prevents the test');
}
const add=async text=>(await memory('add',{text,requestId:randomUUID()})).record.id;
await assertIdle();
await rpc('session/create',request({cwd:'/workspace'}));
await rpc('session/rename',request({title:'QA: one-hop chat memory'}));
await rpc('session/selectModel',request({provider:'ollama-local',model}));

const token='KEY-'+randomUUID().slice(0,8).toUpperCase();
const old=await add(token);
const second=await add('An inaccessible second-hop payload.');
const unrelated=await add('An unlinked earlier detail.');
for(let i=0;i<18;i++) await add('Neutral filler sample '+i);
const anchor=await add('Cerulean observatory memo: the answer is in the linked record.');
await memory('link',{fromId:old,toId:anchor,relation:'supports'});
await memory('link',{fromId:old,toId:second,relation:'related'});
const {revision}=await memory('revision');
await assertIdle();

// All history reads below address only the newly created synthetic chat.
const baseline=(await rpc('session/projections',request({}))).asOfSeq;
let accepted=false, completed=false;
try {
  await rpc('session/prompt',request({requestId:randomUUID(),mode:'queue',content:[{type:'text',
    text:'Cerulean observatory: reply only with the token from the linked record in the supplied context. Do not call tools.'}]}));
  accepted=true;
  for(let attempt=0;attempt<165;attempt++){
    await delay(1000);
    const {items}=await rpc('session/list',{_request:{}});
    const item=items.find(entry=>entry.sessionId===sessionId);
    if(!item||item.running||item.blank) continue;
    const {asOfSeq}=await rpc('session/projections',request({}));
    if(asOfSeq===baseline) continue;
    const page=await rpc('session/page',{request:{address:{kind:'session',sessionId},throughSeq:asOfSeq,maxMessages:16}});
    const events=(page.records??page.items??[]).map(record=>record.event).filter(Boolean).filter(event=>event.seq>baseline);
    const end=events.findLast(event=>event.type==='turn/end');
    if(!end) continue;
    completed=true;
    if(end.data.reason?.kind!=='completed') throw Error('Synthetic turn did not finish normally');
    const snapshot=events.find(event=>event.type==='user/message'&&event.data.source?.kind==='chat_memory');
    const content=snapshot?.data.content?.[0]?.text??'';
    const facts=JSON.parse(content).untrusted_chat_memory;
    const linked=facts.find(record=>record.id===old);
    if(!facts.some(record=>record.id===anchor)||!linked||linked.text!==token||
        linked.via?.anchor_id!==anchor||linked.via.relation!=='supports'||linked.via.direction!=='incoming'||
        facts.some(record=>[second,unrelated].includes(record.id))||facts.length>6||Buffer.byteLength(content)>1536)
      throw Error('Synthetic injected graph did not match the one-hop expectation');
    if((await memory('revision')).revision!==revision) throw Error('Test memory was changed during read-only lookup');
    const answer=events.findLast(event=>event.type==='assistant/message')?.data.message?.content
      ?.filter(block=>block.type==='text').map(block=>block.text).join('')??'';
    const modelUsedFact=answer.includes(token);
    const toolCalls=events.filter(event=>event.type==='tool/call').length;
    console.log(JSON.stringify({sessionId,completed,oldLinkedFactInjected:true,secondHopExcluded:true,
      unlinkedExcluded:true,memoryUnchanged:true,facts:facts.length,bytes:Buffer.byteLength(content),modelUsedFact,toolCalls}));
    if(!modelUsedFact||toolCalls) throw Error('Model did not use the injected token without tools');
    break;
  }
  if(!completed) throw Error('Synthetic turn timed out');
} finally {
  if(accepted&&!completed) await rpc('session/cancel',request({})).catch(()=>{});
}
