// Use only on the disposable synthetic-chat fixture, never production history.
import {readFile} from 'node:fs/promises';
import assert from 'node:assert/strict';
const text=await readFile(process.env.DSH_HOME+'/private-diagnostics/events.jsonl','utf8');
for(const privateText of ['Synthetic long task reference','Synthetic response','Checkpoint:','compact-disconnect-','fixture-model'])assert.ok(!text.includes(privateText),'synthetic content leaked');
const rows=text.trim().split('\n').map(JSON.parse),types=new Set(rows.map(x=>x.event));
for(const type of ['diagnostics_started','agent_created','turn_start','turn_end','model_start','model_first_chunk','model_end','assistant_message','compact_start','compact_end'])assert.ok(types.has(type),`missing metadata event ${type}`);
for(const row of rows)assert.match(row.session,/^[a-f0-9]{24}$/);
assert.ok(rows.some(x=>x.purpose==='compaction'));
console.log(JSON.stringify({passed:true,records:rows.length,events:[...types],contentDetected:false}));
