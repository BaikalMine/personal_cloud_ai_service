const assert=require('node:assert/strict');
const {Readable}=require('node:stream');
const {randomUUID}=require('node:crypto');
const {setTimeout:delay}=require('node:timers/promises');

(async()=>{
 const base='http://127.0.0.1:18088',sessionId='cancel-qa-'+randomUUID().replaceAll('-','');
 const boot=await(await fetch('http://127.0.0.1:18089/session?host=127.0.0.1%3A18088',{headers:{Authorization:'Bearer '+'b'.repeat(64)}})).json();
 const headers={Cookie:boot.cookie.split(';')[0],Origin:base};
 const response=await fetch(base+'/api/session/create',{method:'POST',headers:{...headers,'Content-Type':'application/json'},body:JSON.stringify({type:'client-request',rpcId:randomUUID(),method:'session/create',payload:{args:{request:{sessionId,cwd:'/workspace'}}}})});
 assert.equal((await response.json()).result.ok,true);
 for(const path of ['/api/gateway-files/upload?'+new URLSearchParams({sessionId,path:'/workspace',name:'cancelled.bin',bytes:String(10*1048576)}),'/api/session/uploadFileBinary?'+new URLSearchParams({sessionId,name:'cancelled-attachment.bin'})]){
  const controller=new AbortController(),chunk=Buffer.alloc(32768,0x5a);
  const body=Readable.from((async function*(){for(let i=0;i<320;i++){await delay(20);yield chunk;}})());
  const pending=fetch(base+path,{method:'POST',headers:{...headers,'Content-Type':'application/octet-stream','Content-Length':String(10*1048576)},body,duplex:'half',signal:controller.signal});
  await delay(350);controller.abort();await assert.rejects(pending);body.destroy();
 }
 await delay(1000);console.log('Workspace and native attachment HTTP uploads were interrupted successfully.');
})().catch(error=>{console.error(error);process.exitCode=1;});
