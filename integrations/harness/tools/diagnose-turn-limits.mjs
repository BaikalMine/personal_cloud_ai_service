import { readdir, stat, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { zstdDecompressSync } from 'node:zlib';
if(process.env.HARNESS_PRIVATE_DIAGNOSTICS==='true')throw Error('Session-history scans are disabled in private diagnostics mode; use /opt/harness/private-diagnostics-report.mjs');
const files=[];
async function scan(root){for(const e of await readdir(root,{withFileTypes:true})){const path=join(root,e.name);if(e.isDirectory())await scan(path);else if(e.name==='session.v4.jsonl.zstd')files.push({path,mtime:(await stat(path)).mtimeMs});}}
await scan('/data/dsh/sessions');
const newest=files.sort((a,b)=>b.mtime-a.mtime)[0];
const data=await readFile(newest.path),magic=Buffer.from([0x28,0xb5,0x2f,0xfd]),starts=[];
for(let at=data.indexOf(magic);at>=0;at=data.indexOf(magic,at+4))starts.push(at);
let text='';for(let i=0;i<starts.length;i++){try{text+=zstdDecompressSync(data.subarray(starts[i],starts[i+1])).toString('utf8')}catch{}}
const rows=text.split('\n').filter(Boolean).map(line=>{try{return JSON.parse(line)}catch{return null}}).filter(Boolean);
for(const row of rows.filter(x=>['turn/end','compaction/end','request/context','goal/update','goal/state'].includes(x.type)).slice(-25)) {
 console.log(JSON.stringify({type:row.type,time:row.time,reason:row.data?.reason,error:row.data?.error,contextWindow:row.data?.contextWindow,keys:Object.keys(row.data||{})}));
}
const turns=rows.filter(x=>x.type==='turn/start').slice(-8);
for(const turn of turns){
 const end=rows.find(x=>x.type==='turn/end'&&x.data?.turn===turn.data?.turn&&x.time>=turn.time);
 const messages=rows.filter(x=>x.type==='assistant/message'&&x.data?.turn===turn.data?.turn),last=messages.at(-1);
 const response=last?.data?.message?.source?.replayState?.response;
 const finish=last?.data?.stream?.find(e=>e?.chunk?.type==='finish')?.chunk?.reason;
 console.log(JSON.stringify({turn:turn.data?.turn,start:turn.time,duration:end?end.time-turn.time:null,steps:rows.filter(x=>x.type==='step/start'&&x.data?.turn===turn.data?.turn).length,lastUsage:last?.data?.usage,messageKeys:Object.keys(last?.data?.message||{}),sourceKeys:Object.keys(last?.data?.message?.source||{}),stopReason:response?.stopReason,finish}));
}
console.log(JSON.stringify({goalTypes:[...new Set(rows.map(x=>x.type).filter(x=>/goal|budget|limit/.test(x)))]}));
for(const row of rows.filter(x=>x.type==='goal/change').slice(-10)) {
 const d=row.data||{}, g=d.goal||d.value||d;
 console.log(JSON.stringify({goalTime:row.time,dataKeys:Object.keys(d),goalKeys:Object.keys(g),phase:g.phase,activation:g.activation,roundsStarted:g.roundsStarted,maxGoalRounds:g.maxGoalRounds,reason:g.reason?.code,blocked:g.blockedReason?.code}));
}
