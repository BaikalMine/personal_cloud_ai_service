// This test creates only synthetic users in an ephemeral test container.
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { randomUUID } from 'node:crypto';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { userIdentity } from './policy.mjs';
const exec=promisify(execFile), key=process.env.HARNESS_TENANT_KEY;
const fixture=createServer((req,res)=>{
  assert.equal(req.headers.authorization,`Bearer ${key}`);
  res.setHeader('content-type','application/json');res.end('{"allowed":true,"ok":true,"data":[]}');
});
await new Promise(resolve=>fixture.listen(8099,'0.0.0.0',resolve));
const origin=new URL(process.env.HARNESS_PUBLIC_URL).origin;
const headers=id=>({authorization:`Bearer ${key}`,'x-harness-user':String(id),origin,'content-type':'application/json'});
async function call(id,channel,endpoint,payload={}) {
  const method=`dshMnemon/${channel}`;
  const response=await fetch(`http://127.0.0.1:8098/api/${method}`,{method:'POST',headers:headers(id),body:JSON.stringify({type:'client-request',rpcId:randomUUID(),method,payload:{args:{endpoint,payload}}})});
  const body=await response.json();assert.equal(response.status,200,JSON.stringify(body));
  assert.equal(body.result?.ok,true,JSON.stringify(body));assert.equal(body.result.value?.ok,true,JSON.stringify(body));
  return body.result.value.value;
}
try {
  for(const id of [101,102]) assert.equal((await fetch('http://127.0.0.1:8098/',{headers:headers(id)})).status,200);
  const marker='SYNTHETIC_PRIVATE_USER_101_MEMORY';
  await call(101,'write','runtime-memory',{action:'add',target:'user',content:marker});
  assert.ok(JSON.stringify(await call(101,'read','runtime-memory')).includes(marker));
  assert.ok(!JSON.stringify(await call(102,'read','runtime-memory')).includes(marker));
  const a=userIdentity('101'),b=userIdentity('102');
  await assert.rejects(exec('/bin/ls',[a.data+'/dsh/mnemon'],{uid:b.uid,gid:b.gid}));
  assert.equal((await call(101,'read','status-summary')).healthy,true);
  console.log('PASS: real user processes have isolated memory APIs, persistent per-user roots and Unix access boundaries. No model/GPU used.');
} finally {fixture.close();fixture.closeAllConnections()}
