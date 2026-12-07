// Read only the dedicated metadata journal, never Harness session history.
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { privateRecord } from '/opt/harness/node_modules/@ai-gateway/harness-ui/private-diagnostics.mjs';
const root=join(process.env.DSH_HOME,'private-diagnostics');
const records=[];let invalid=0;
for(const name of ['events.jsonl.2','events.jsonl.1','events.jsonl']){
 let text;
 try{text=await readFile(join(root,name),'utf8');}catch(error){if(error.code==='ENOENT')continue;throw Error('Private diagnostics unavailable');}
 for(const line of text.split('\n').filter(Boolean)){
  try{const raw=JSON.parse(line),safe=privateRecord(raw.event,raw.session,raw,raw.at_ms);if(safe)records.push(safe);else invalid++;}catch{invalid++;}
 }
}
const totals={};for(const row of records)totals[row.event]=(totals[row.event]||0)+1;
console.log(JSON.stringify({schema:1,records:records.length,invalid,totals}));
for(const row of records.slice(-60))console.log(JSON.stringify(row));
