import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID } from 'node:crypto';
const address = Object.values(networkInterfaces()).flat().find(x => x.family === 'IPv4' && !x.internal).address;
const publicUrl = new URL(process.env.HARNESS_PUBLIC_URL);
async function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({hostname:address,port,path,method:body?'POST':'GET',headers}, res => {
      let text=''; res.setEncoding('utf8'); res.on('data',c=>text+=c);
      res.on('end',()=>{ if(res.statusCode!==200)return reject(new Error(`HTTP ${res.statusCode}`)); try{resolve(JSON.parse(text));}catch{reject(new Error('Invalid JSON'));} });
    });
    req.setTimeout(15000,()=>req.destroy(new Error('Timeout'))); req.on('error',reject);req.end(body);
  });
}
const bootstrap=await call(3082,`/session?host=${encodeURIComponent(publicUrl.host)}`,{Authorization:`Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`});
async function rpc(method,args){
  const r=await call(3080,`/api/${method}`,{Host:publicUrl.host,Origin:publicUrl.origin,Cookie:bootstrap.cookie.split(';')[0],'Content-Type':'application/json'},JSON.stringify({type:'client-request',rpcId:randomUUID(),method,payload:{args}}));
  if(!r.result?.ok)throw new Error(`RPC rejected: ${method}`);
  return r.result.value;
}
const current=await rpc('settings/describe',{});
const ns=current.namespaces.find(x=>x.ns==='llm-pi-ai');
const models=ns?.value?.providers?.['ollama-local']?.models;
if(!current.writable||!Array.isArray(models)||!models.length)throw new Error('Local settings unavailable');
const updated=models.map(m=>{
  if(m.contextWindow!==131072||m.maxTokens!==32768) return m;
  return {...m,maxTokens:65536};
});
if(process.env.APPLY_OUTPUT_BUDGET==='true' && JSON.stringify(models)!==JSON.stringify(updated)){
  await rpc('settings/mutate',{ns:'llm-pi-ai',ops:[{op:'set',path:['providers','ollama-local','models'],value:updated}],expectedRevision:ns.revision});
}
const checked=await rpc('settings/describe',{});
const actual=checked.namespaces.find(x=>x.ns==='llm-pi-ai').value.providers['ollama-local'].models;
console.log(JSON.stringify({models:actual.map(m=>({id:m.id,contextWindow:m.contextWindow,maxTokens:m.maxTokens})),applies:ns.applies}));
if(process.env.APPLY_OUTPUT_BUDGET==='true' && actual.some((m,i)=>m.maxTokens!==updated[i].maxTokens))throw new Error('Budget verification failed');
