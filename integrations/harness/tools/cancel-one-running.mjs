import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { randomUUID } from 'node:crypto';
const address=Object.values(networkInterfaces()).flat().find(x=>x.family==='IPv4'&&!x.internal).address;
const url=new URL(process.env.HARNESS_PUBLIC_URL);
async function call(port,path,headers,body){return new Promise((resolve,reject)=>{const req=request({hostname:address,port,path,method:body?'POST':'GET',headers},res=>{let text='';res.setEncoding('utf8');res.on('data',v=>text+=v);res.on('end',()=>{if(res.statusCode!==200)return reject(Error('request failed'));try{resolve(JSON.parse(text));}catch{reject(Error('invalid response'));}});});req.setTimeout(10000,()=>req.destroy(Error('timeout')));req.on('error',reject);req.end(body);});}
const boot=await call(3082,`/session?host=${encodeURIComponent(url.host)}`,{Authorization:`Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`});
async function rpc(method,args){const response=await call(3080,`/api/${method}`,{Host:url.host,Origin:url.origin,Cookie:boot.cookie.split(';')[0],'Content-Type':'application/json'},JSON.stringify({type:'client-request',rpcId:randomUUID(),method,payload:{args}}));if(!response.result?.ok)throw Error('rpc rejected');return response.result.value;}
const list=await rpc('session/list',{_request:{}});const running=list.items.filter(x=>x.running);
if(running.length!==1)throw Error(`expected exactly one active session; found ${running.length}`);
const result=await rpc('session/cancel',{request:{sessionId:running[0].sessionId}});
console.log(JSON.stringify({running:running.length,cancelAccepted:result?.accepted===true}));
