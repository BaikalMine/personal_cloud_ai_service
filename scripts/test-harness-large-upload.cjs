const assert = require('node:assert/strict');
const { Readable } = require('node:stream');
const { createHash, randomUUID } = require('node:crypto');
const { mkdir, writeFile } = require('node:fs/promises');

(async () => {
  const base='http://127.0.0.1:18088', sessionId='upload-qa-'+randomUUID().replaceAll('-','');
  const boot=await (await fetch('http://127.0.0.1:18089/session?host=127.0.0.1%3A18088',{headers:{Authorization:'Bearer '+'b'.repeat(64)}})).json();
  const cookie=boot.cookie.split(';')[0], headers={Cookie:cookie,Origin:base};
  const rpc=async(method,request)=>{
    const response=await fetch(base+'/api/'+method,{method:'POST',headers:{...headers,'Content-Type':'application/json'},body:JSON.stringify({type:'client-request',rpcId:randomUUID(),method,payload:{args:{request}}})});
    const result=await response.json();assert.equal(result.result?.ok,true,JSON.stringify(result));return result.result.value;
  };
  await rpc('session/create',{sessionId,cwd:'/workspace'});
  await rpc('session/rename',{sessionId,title:'Large upload verification'});
  const bytes=500*1024*1024, chunk=Buffer.alloc(1024*1024,0x5a);
  const suffix=randomUUID();
  const data=()=>Readable.from((function*(){for(let i=0;i<500;i++)yield chunk;})());
  const post=async(path)=>{
    const response=await fetch(base+path,{method:'POST',headers:{...headers,'Content-Type':'application/octet-stream','Content-Length':String(bytes)},body:data(),duplex:'half'});
    const value=await response.json();assert.equal(response.status,200,JSON.stringify(value));assert.equal(value.ok,true,JSON.stringify(value));return value.value;
  };
  const native=await post('/api/session/uploadFileBinary?'+new URLSearchParams({sessionId,name:'native-'+suffix+'.bin'}));
  assert.equal(native.file.bytes,bytes);
  const file=await post('/api/gateway-files/upload?'+new URLSearchParams({sessionId,path:'/workspace',name:'workspace-'+suffix+'.bin',bytes:String(bytes)}));
  assert.equal(file.bytes,bytes);
  const download=await fetch(base+'/api/gateway-files/download?'+new URLSearchParams({sessionId,path:file.path}),{headers});
  assert.equal(download.status,200);
  const actual=createHash('sha256'),expected=createHash('sha256');
  for await(const part of download.body)actual.update(part);
  for(let i=0;i<500;i++)expected.update(chunk);
  assert.equal(actual.digest('hex'),expected.digest('hex'));
  const output='artifacts/harness-large-upload-20261027';await mkdir(output,{recursive:true});
  await writeFile(output+'/report.json',JSON.stringify({bytes,nativeUpload:true,workspaceUpload:true,downloadHashMatches:true,gpuCalls:0},null,2));
  console.log('500 MiB native attachment and workspace HTTP uploads passed, download SHA-256 matches.');
})().catch(error=>{console.error(error);process.exitCode=1;});
