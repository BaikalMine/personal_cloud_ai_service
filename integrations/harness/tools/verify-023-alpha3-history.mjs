import assert from 'node:assert/strict';
import { Context } from '@deepseek-ai/cordis';
import { AgentRegistry } from '@deepseek-ai/dsh-agent';
import { AgentLoop } from '@deepseek-ai/dsh-agent-loop';
import { LlmAdapter, LlmRuntime, createUserMessage } from '@deepseek-ai/dsh-llm';
import { SessionStore } from '@deepseek-ai/dsh-session';
import { SessionProjectionRegistry } from '@deepseek-ai/dsh-session-projection';
import * as Persistence from '@deepseek-ai/dsh-session-persistence-jsonl';
import { SystemPrompt } from '@deepseek-ai/dsh-system-prompt';
import { ToolRuntime } from '@deepseek-ai/dsh-tools';

const phase = process.argv[2];
assert(['seed-rc4','append-alpha','reopen-rc4'].includes(phase));
const id = 'synthetic-alpha3-history-roundtrip';
const storage = '/proof/synthetic-sessions';
const marker = text => 'synthetic history marker ' + text;
const ctx = new Context();
let handle;
try {
  new SessionStore(ctx);
  await ctx.plugin(SessionProjectionRegistry);
  await ctx.plugin(SystemPrompt, {});
  await ctx.plugin(AgentRegistry);
  await ctx.plugin(Persistence, {root:storage});
  const tools = new ToolRuntime(ctx);
  if (phase === 'append-alpha') {
    assert.equal(typeof tools.setRoot,'function');
    const { NativeToolRegistry } = await import('@deepseek-ai/dsh-tool-registry-native');
    tools.setRoot(new NativeToolRegistry());
  } else {
    const { NativeToolExecutor } = await import('@deepseek-ai/dsh-tool-executor-native');
    tools.setExecutor(new NativeToolExecutor(ctx, {}));
  }
  const llm = new LlmRuntime(ctx);
  class StubAdapter extends LlmAdapter {
    async *stream() {
      yield {type:'text-delta',index:0,text:marker('reply ' + phase)};
      yield {type:'finish',reason:{kind:'stop'}};
    }
  }
  llm.registerAdapter(['ollama-local'],new StubAdapter());
  await ctx.plugin(AgentLoop,{agents:[]});
  const options = {agentOptions:{provider:'ollama-local',model:'synthetic'}};
  handle = phase === 'seed-rc4'
    ? await ctx.agents.create({...options,sessionId:id})
    : await ctx.agents.resume({...options,resumeSessionId:id});
  const agent = handle.agent;
  const history = JSON.stringify(agent.session.snapshotEvents());
  if (phase !== 'seed-rc4') assert(history.includes(marker('reply seed-rc4')), 'rc.4 baseline turn not readable');
  if (phase === 'reopen-rc4') assert(history.includes(marker('reply append-alpha')), 'alpha-written turn not readable in rc.4');
  agent.followup(createUserMessage({source:{kind:'user'}, content:[{type:'text',text:marker(phase)}]}));
  await agent.whenIdle();
  const events = agent.session.snapshotEvents();
  const reason = events.findLast(event => event.type === 'turn/end')?.data.reason;
  assert.equal(reason?.kind,'completed',JSON.stringify(reason));
  assert(JSON.stringify(events).includes(marker('reply ' + phase)));
  console.log(phase + ': synthetic session read and persisted');
} finally {
  if (handle) await handle.dispose();
  await ctx.fiber.dispose();
}
