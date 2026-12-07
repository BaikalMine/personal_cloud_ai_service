import assert from 'node:assert/strict';
import {mkdtemp,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import test from 'node:test';
import {Context} from '@deepseek-ai/cordis';
import {AgentRegistry} from '@deepseek-ai/dsh-agent';
import {AgentLoop} from '@deepseek-ai/dsh-agent-loop';
import {LlmRuntime,LlmAdapter,createUserMessage} from '@deepseek-ai/dsh-llm';
import {SessionStore} from '@deepseek-ai/dsh-session';
import {SessionProjectionRegistry} from '@deepseek-ai/dsh-session-projection';
import * as JsonlPersistence from '@deepseek-ai/dsh-session-persistence-jsonl';
import {SystemPrompt} from '@deepseek-ai/dsh-system-prompt';
import {ToolRuntime} from '@deepseek-ai/dsh-tools';
import {NativeToolExecutor} from '@deepseek-ai/dsh-tool-executor-native';
import {CHAT_MEMORY_SOURCE,registerChatMemoryRuntime} from './chat-memory-runtime.mjs';
import {createChatMemoryStore} from './chat-memory-store.mjs';
import {buildChatMemoryProjection} from './chat-memory-projection.mjs';

const facts = text => JSON.stringify({untrusted_chat_memory:[{status:'important',text}]});
const snapshots = request => request.messages.filter(message => message.source?.kind === CHAT_MEMORY_SOURCE);

test('native model boundary and expandable session event carry the same scoped snapshot',async t=>{
  const ctx = new Context(), handles = [], events = [], requests = [], reads = [];
  const storage = await mkdtemp(join(tmpdir(),'synthetic-memory-resume-'));
  t.after(async()=>{
    try {
      for (const handle of handles.reverse()) await handle.dispose();
      await ctx.fiber.dispose();
    } finally { await rm(storage,{recursive:true,force:true}); }
  });
  new SystemPrompt(ctx,{});
  new SessionStore(ctx);
  await ctx.plugin(SessionProjectionRegistry);
  await ctx.plugin(AgentRegistry);
  await ctx.plugin(JsonlPersistence,{root:join(storage,'sessions')});
  const tools = new ToolRuntime(ctx);
  tools.setExecutor(new NativeToolExecutor(ctx,{}));
  const llm = new LlmRuntime(ctx);
  class Adapter extends LlmAdapter {
    async *stream(request) {
      requests.push(request);
      yield {type:'text-delta',index:0,text:'Synthetic reply'};
      yield {type:'finish',reason:{kind:'stop'}};
    }
  }
  llm.registerAdapter(['ollama-local'],new Adapter());
  await ctx.plugin(AgentLoop,{agents:[]});
  const current = new Map([['synthetic-own',facts('SYNTHETIC-PRIVATE-FACT')],['synthetic-other',facts('SYNTHETIC-OTHER-FACT')]]);
  const store = createChatMemoryStore({dshHome:storage});
  registerChatMemoryRuntime(ctx,store, {project:async ({sessionId,query,signal})=>{
    reads.push([sessionId,query]);
    if (sessionId==='synthetic-graph') return buildChatMemoryProjection({store,sessionId,query,signal});
    return current.get(sessionId) ?? '';
  }});
  ctx.on('session/event',(session,event)=>{ if (event.type==='user/message' && event.data.source?.kind===CHAT_MEMORY_SOURCE) events.push([session.id,event]); });
  async function create(id, options = {}) {
    const handle = await ctx.agents.create({sessionId:id,agentOptions:{provider:'ollama-local',model:'synthetic'},...options});
    handles.push(handle);
    return handle.agent;
  }
  async function run(agent,text) {
    agent.followup(createUserMessage({source:{kind:'user'},content:[{type:'text',text}]}));
    await agent.whenIdle();
    const outcome = agent.session.snapshotEvents().findLast(event=>event.type==='turn/end')?.data.reason;
    assert.notEqual(outcome?.kind,'error',JSON.stringify(outcome));
    return requests.at(-1);
  }
  let agent = await create('synthetic-own');
  let request = await run(agent,'Find the test fact');
  assert.equal(request.sessionId,'synthetic-own');
  assert.equal(snapshots(request).length,1);
  assert.deepEqual(snapshots(request)[0],events[0][1].data);
  assert.match(JSON.stringify(snapshots(request)),/SYNTHETIC-PRIVATE-FACT/);
  const originalSeq = events[0][1].seq;
  const originalJournal = agent.session.snapshotEvents();
  await handles.pop().dispose();
  const restored = await ctx.agents.resume({resumeSessionId:'synthetic-own',
    agentOptions:{provider:'ollama-local',model:'synthetic'}});
  handles.push(restored);
  agent = restored.agent;
  const restoredJournal = agent.session.snapshotEvents();
  assert.deepEqual(restoredJournal.slice(0,originalJournal.length),originalJournal,'opening must preserve all prior events');
  assert.ok(restoredJournal.slice(originalJournal.length).every(event=>event.type==='session/end-seed'),
    'only the SDK lifecycle marker may be appended during resume');
  await run(agent,'Same data');
  assert.equal(events.length,1,'unchanged projection must not create another block');

  current.set(agent.session.id,facts('SYNTHETIC-UPDATED-FACT'));
  request = await run(agent,'Updated data');
  assert.equal(snapshots(request).length,1);
  assert.match(JSON.stringify(snapshots(request)),/SYNTHETIC-UPDATED-FACT/);
  assert.doesNotMatch(JSON.stringify(request.messages),/SYNTHETIC-PRIVATE-FACT/);
  assert.deepEqual(events.at(-2)[1].surfaceOp,{op:'replace',startSeq:originalSeq,endSeq:originalSeq});
  assert.equal(events.at(-1)[1].surfaceOp,'append','updated snapshot must be visible as an injected context row');
  assert.deepEqual(snapshots(request)[0],events.at(-1)[1].data);

  const other = await create('synthetic-other');
  request = await run(other,'Other chat');
  assert.match(JSON.stringify(snapshots(request)),/SYNTHETIC-OTHER-FACT/);
  assert.doesNotMatch(JSON.stringify(request.messages),/SYNTHETIC-PRIVATE-FACT|SYNTHETIC-UPDATED-FACT/);

  const seed = agent.session.snapshotEvents();
  const child = await create('synthetic-child',{seed,inheritedEventCount:seed.length,meta:{origin:'subagent',isSeeded:true}});
  request = await run(child,'Child request');
  assert.doesNotMatch(JSON.stringify(request.messages),/SYNTHETIC-PRIVATE-FACT|SYNTHETIC-UPDATED-FACT/);
  assert.doesNotMatch(JSON.stringify(child.session.snapshotEvents()),/SYNTHETIC-PRIVATE-FACT|SYNTHETIC-UPDATED-FACT/);
  assert.ok(!reads.some(([id])=>id===child.session.id));

  const seen = reads.length;
  request = await run(agent,'Не используй мою память в этом запросе.');
  assert.equal(reads.length,seen);
  assert.doesNotMatch(JSON.stringify(request.messages),/SYNTHETIC-UPDATED-FACT/);
  current.delete(agent.session.id);
  request = await run(agent,'Confirmed after fact deletion');
  assert.doesNotMatch(JSON.stringify(request.messages),/SYNTHETIC-UPDATED-FACT/);
  assert.ok(reads.some(([id,query])=>id===agent.session.id && query.includes('Updated data')));

  const graphID = 'synthetic-graph';
  const old = await store.add(graphID,'The early decision used a brass latch.');
  const secondHop = await store.add(graphID,'Second-hop detail: a hidden gasket.');
  const disconnected = await store.add(graphID,'Unlinked old detail.');
  const foreign = await store.add('synthetic-foreign','Unrelated private fixture.',undefined,{status:'critical'});
  for (let i = 0; i < 20; i++) await store.add(graphID,'Filler ' + i);
  const anchor = await store.add(graphID,'Cerulean observatory design.');
  await store.link(graphID,old.id,anchor.id,'supports','A note must not be injected.');
  await store.link(graphID,old.id,secondHop.id,'related');
  assert.ok(!(await store.projectionCandidates(graphID)).records.some(record=>record.id===old.id));
  const before = await store.status(graphID);
  const graphChat = await create(graphID);
  request = await run(graphChat,'Cerulean');
  assert.equal(snapshots(request).length,1);
  assert.deepEqual(snapshots(request)[0],events.at(-1)[1].data);
  const body = snapshots(request)[0].content[0].text;
  const graphFacts = JSON.parse(body).untrusted_chat_memory;
  const ids = graphFacts.map(row=>row.id);
  assert.ok(ids.includes(anchor.id) && ids.includes(old.id));
  assert.ok(![secondHop.id,disconnected.id,foreign.id].some(id=>ids.includes(id)));
  assert.deepEqual(graphFacts.find(row=>row.id===old.id).via,{anchor_id:anchor.id,relation:'supports',direction:'incoming'});
  assert.doesNotMatch(body,/A note must not be injected/);
  assert.ok(graphFacts.length<=6 && Buffer.byteLength(body)<=1536);
  assert.deepEqual(await store.status(graphID),before,'automatic graph lookup must be read-only');

  request = await run(graphChat,'Не используй мою память. Cerulean');
  assert.equal(snapshots(request).length,0);
});
