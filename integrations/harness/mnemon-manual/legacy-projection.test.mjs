// Mount beside the packaged UI modules; use only the SDK's in-memory session.
import assert from 'node:assert/strict';
import test from 'node:test';
import { Context } from '@deepseek-ai/cordis';
import { createUserMessage } from '@deepseek-ai/dsh-llm';
import { SessionStore } from '@deepseek-ai/dsh-session';
import { BasicCompactionEngine } from '@deepseek-ai/dsh-compaction-basic';

test('legacy Mnemon snapshot is visible in history, not on model or summarizer input', async t => {
  const ctx = new Context();
  t.after(() => ctx.fiber.dispose());
  const sessions = new SessionStore(ctx);
  const session = sessions.create('synthetic-legacy-snapshot');
  const heading = 'MNEMON RUNTIME MEMORY SNAPSHOT\n';
  const source = { kind: 'dsh-mnemon', form: 'recall' };
  const append = (source, text) => session.append('user/message',
    createUserMessage({source,content:[{type:'text',text}]}), {surfaceOp:'append'});
  const legacy = append(source, heading + 'SYNTHETIC_PRIVATE_BODY');
  const quoted = append({kind:'user'}, heading + 'SYNTHETIC_USER_QUOTE');
  const manual = append(source, 'SYNTHETIC_MANUAL_RESULT');
  const guidance = append({kind:'dsh-mnemon',form:'instructions'}, 'Explain this heading: ' + heading);
  const active = append({kind:'chat_memory',form:'recall'}, 'SYNTHETIC_CURRENT_CHAT');
  const tail = append({kind:'user'}, 'SYNTHETIC_RETAINED_TAIL');
  const before = JSON.stringify(session.snapshotEvents());

  const ids = messages => messages.map(m=>m.id);
  assert.deepEqual(ids(session.deriveMessages()), [quoted, manual, guidance, active, tail].map(e=>e.data.id));
  assert.equal(JSON.stringify(session.snapshotEvents()), before);

  // Exercise the packaged transaction and its actual region selector/filter.
  // Substitute only pricing, the summarizer response and idle scheduling.
  let input;
  const engine = Object.create(BasicCompactionEngine.prototype, {
    ctx:{value:{sessions,tokenMeter:{
      measure:s=>({nodes:s.surface.nodes.map(seq=>({seq,tokens:100,heuristicTokens:100}))}),
      estimateMessage:()=>1,
    }}},
    summarize:{value:async request=>{
      input = request.messages;
      return {summary:[{type:'text',text:'Synthetic checkpoint'}],provider:'fixture',model:'fixture'};
    }},
  });
  const signal = AbortSignal.timeout(5000);
  const result = await engine.compactNow({session,runMaintenance:fn=>fn(signal)},signal);
  assert.ok(result.shadowedSeqs.includes(legacy.seq), 'legacy event must actually enter the selected span');
  assert.deepEqual(ids(input), [quoted, manual, guidance].map(e=>e.data.id));
  assert.equal(session.eventAt(legacy.seq).data.content[0].text, heading + 'SYNTHETIC_PRIVATE_BODY');
  assert.equal(JSON.stringify(session.snapshotEvents().slice(0, JSON.parse(before).length)), before);
});
