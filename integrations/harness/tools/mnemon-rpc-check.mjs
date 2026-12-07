import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
const origin = new URL(process.env.HARNESS_PUBLIC_URL);
const host = process.env.HARNESS_BIND_HOST || Object.values(networkInterfaces()).flat().find(x=>x.family==='IPv4'&&!x.internal)?.address;
const pairing = await fetch(`http://${host}:3082/session?host=${origin.host}`, {headers:{authorization:`Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`}});
assert.equal(pairing.status, 200);
const cookie = (await pairing.json()).cookie.split(';')[0];
async function rpc(channel, endpoint, payload={}) {
  const method=`dshMnemon/${channel}`;
  const result=await new Promise((resolve,reject)=>{
    const req=request({hostname:host,port:3080,path:`/api/${method}`,method:'POST',headers:{host:origin.host,origin:origin.origin,cookie,'content-type':'application/json'}},res=>{
      let text='';res.setEncoding('utf8');res.on('data',chunk=>text+=chunk);res.on('end',()=>{try{assert.equal(res.statusCode,200,text);resolve(JSON.parse(text));}catch(e){reject(e)}});
    });req.on('error',reject);req.setTimeout(15000,()=>req.destroy(Error('test timeout')));
    req.end(JSON.stringify({type:'client-request',rpcId:randomUUID(),method,payload:{args:{endpoint,payload}}}));
  });
  assert.equal(result.result?.ok,true,JSON.stringify(result));
  const inner=result.result.value;
  assert.equal(inner?.ok,true,JSON.stringify(result));
  return inner.value;
}
const summary=await rpc('read','status-summary');
assert.equal(summary.healthy,true,'Mnemon is not healthy');
if (process.env.MNEMON_PRODUCTION_CHECK === 'true') {
  assert.equal(summary.dataDir,process.env.DSH_HOME+'/mnemon');
  const settings=await rpc('settings','get');
  assert.equal(settings.value.idleReview.enabled,false);
  assert.equal(settings.value.embedding.enabled,false);
  assert.equal(settings.value.syncEnabled,false);
  console.log('Production Mnemon is healthy and uses private persistent storage');
  process.exit(0);
}
console.log(JSON.stringify({healthy:summary.healthy,summaryKeys:Object.keys(summary)}));
const marker='SYNTHETIC_MEMORY_CHECK: prefer concise answers in Russian';
if (process.env.MNEMON_READ_ONLY_CHECK !== 'true') await rpc('write','runtime-memory',{action:'add',target:'user',content:marker});
const memory=await rpc('read','runtime-memory');
assert.ok(JSON.stringify(memory).includes(marker),'memory write/read failed');
console.log(process.env.MNEMON_READ_ONLY_CHECK === 'true' ? 'Mnemon memory persisted across restart' : 'Mnemon authenticated remote memory write/read passed');
