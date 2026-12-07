import {randomUUID} from 'node:crypto';
import {buildChatMemoryProjection} from './chat-memory-projection.mjs';

export const CHAT_MEMORY_SOURCE = 'chat_memory';
const CLEARED = 'No active chat_memory snapshot. Earlier snapshots are not current.';
const optOut = /(?:^|\n)\s*\/no-memory\b|\b(?:do not|don't|never)\s+(?:read|use|load|access|check)\s+(?:the\s+|my\s+|saved\s+|chat\s+)*(?:memory|chat_memory)\b|не\s+(?:читай(?:те)?|используй(?:те)?|открывай(?:те)?|загружай(?:те)?|обращай(?:тесь|ся))\s+(?:к\s+)?(?:(?:мою|моей|постоянную|постоянной|сохранённую|сохраненную|сохранённой|сохраненной)\s+)*(?:памят[ьи]|chat_memory)|\bwithout (?:using )?(?:chat_)?memory\b|без\s+(?:использования\s+)?памяти/iu;

function own(event) {
  return event?.type === 'user/message' && event.data.source?.kind === CHAT_MEMORY_SOURCE &&
    event.data.source.form !== 'cleared';
}

function snapshot(text, form = 'recall') {
  return {id:randomUUID(), role:'user', content:[{type:'text',text}],
    source:{kind:CHAT_MEMORY_SOURCE,form}};
}

// The append-only transcript remains auditable. Replace only this plugin's
// previous active node, never a message belonging to the user or another plugin.
function replace(session, event, message) {
  session.append('user/message',message,{surfaceOp:{op:'replace',startSeq:event.seq,endSeq:event.seq},sourceEventSeqs:[event.seq]});
}

export function registerChatMemoryRuntime(ctx, store, {project=buildChatMemoryProjection}={}) {
  if (typeof ctx.on !== 'function') return;
  const configured = new WeakSet();
  ctx.on('agent/created', ({agent}) => {
    if (!agent?.ctx?.on || configured.has(agent)) return;
    configured.add(agent);
    const session = agent.session;
    if (!session?.surface || typeof session.eventAt !== 'function') return;
    let active;
    for (const seq of session.surface.nodes) {
      const event = session.eventAt(seq);
      if (own(event)) active = event;
    }
    let turn, query = '', human = false, blocked = false, prepared;
    agent.ctx.on('session/event', (subject,event) => {
      if (subject !== session) return;
      if (own(event)) {
        active = event;
        if (prepared) prepared.append = false;
      }
      else if (active && event.sourceEventSeqs?.includes(active.seq) &&
          !session.surface.nodes.includes(active.seq)) active = undefined;
      if (event.type === 'turn/end') { query = ''; prepared = undefined; }
    });

    agent.ctx.on('agent/pre-step', async ({signal,turn:nextTurn,step}, next) => {
      const decision = await next();
      if (decision.kind !== 'enter' || signal?.aborted || agent.session !== session) return decision;
      if (turn !== nextTurn) {
        turn = nextTurn; query = ''; human = false; blocked = false;
      }
      if (session.header?.origin !== 'subagent') {
        for (const message of decision.messages ?? []) {
          if (message.source?.kind !== 'user') continue;
          human = true;
          for (const block of message.content ?? []) if (block.type === 'text' && typeof block.text === 'string') {
            if (optOut.test(block.text)) blocked = true;
            query = (query + ' ' + block.text.slice(0,192)).slice(-192);
          }
        }
      }
      const pending = {turn,step,signal,text:'',append:false};
      prepared = pending;
      if (human && !blocked && session.header?.origin !== 'subagent') {
        try { pending.text = await project({store,sessionId:session.id,query,signal}); }
        catch { /* Memory is optional; do not retain unconfirmed old facts. */ }
      }
      if (prepared !== pending || signal?.aborted || agent.session !== session) return decision;
      if (active && !session.surface.nodes.includes(active.seq)) active = undefined;
      if (active?.data.content[0]?.text === pending.text) return decision;
      if (active) {
        replace(session,active,snapshot(CLEARED,'cleared'));
        active = undefined;
      }
      if (pending.text) {
        pending.append = true;
        return {...decision,messages:[...decision.messages,snapshot(pending.text)]};
      }
      return decision;
    }, {prepend:true});

    // Model-switch / overflow compaction may occur after pre-step. Restore the
    // active node only if it was consumed and there is no pending normal append.
    agent.ctx.on('agent/request', async ({signal,turn,step}, next) => {
      const config = await next();
      const pending = prepared;
      if (pending?.text && pending.turn === turn && pending.step === step &&
          pending.signal === signal && !pending.append && !signal?.aborted &&
          agent.session === session && (!active || !session.surface.nodes.includes(active.seq))) {
        session.append('user/message',snapshot(pending.text),{surfaceOp:'append'});
      }
      return config;
    }, {prepend:true});
  });
}
