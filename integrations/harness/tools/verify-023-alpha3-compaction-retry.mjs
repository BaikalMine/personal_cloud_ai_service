import assert from 'node:assert/strict';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createRequire } from 'node:module';
import { Context } from '@deepseek-ai/cordis';
import { AgentRegistry } from '@deepseek-ai/dsh-agent';
import { AgentLoop } from '@deepseek-ai/dsh-agent-loop';
import { BasicCompactionEngine } from '@deepseek-ai/dsh-compaction-basic';
import { LlmAdapter, LlmRuntime, createUserMessage } from '@deepseek-ai/dsh-llm';
import { SessionStore } from '@deepseek-ai/dsh-session';
import { SessionProjectionRegistry } from '@deepseek-ai/dsh-session-projection';
import * as Persistence from '@deepseek-ai/dsh-session-persistence-jsonl';
import { SystemPrompt } from '@deepseek-ai/dsh-system-prompt';
import { TokenMeter } from '@deepseek-ai/dsh-token-meter';
import { ToolRuntime } from '@deepseek-ai/dsh-tools';
import { NativeToolRegistry } from '@deepseek-ai/dsh-tool-registry-native';

const require = createRequire(import.meta.url);
assert.equal(require('@deepseek-ai/dsh-compaction-basic/package.json').version, '0.2.3-alpha.3');
const mode = process.argv[2];
assert(['baseline', 'patched'].includes(mode));
const intent = 'Review the synthetic file; do not edit it or publish the results.';
const partial = 'DISCARD_THIS_INCOMPLETE_CHECKPOINT';
const complete = '## Primary Request and Intent\n- Review only; no edits or publication.\n## Next Step\n- Finish the synthetic review.';
const cap = 8192;

async function exercise(name, finishes, { auto = false, cancelAfterCap = false, empty = false } = {}) {
  const ctx = new Context();
  const dir = await mkdtemp(join(tmpdir(), 'harness-compaction-qa-'));
  const abort = new AbortController();
  const calls = [];
  let handle;
  try {
    new SessionStore(ctx);
    await ctx.plugin(SessionProjectionRegistry);
    await ctx.plugin(SystemPrompt, {});
    await ctx.plugin(AgentRegistry);
    await ctx.plugin(Persistence, { root: dir });
    await ctx.plugin(TokenMeter);
    new ToolRuntime(ctx).setRoot(new NativeToolRegistry());
    const llm = new LlmRuntime(ctx);
    class ScriptedAdapter extends LlmAdapter {
      async resolveModel(provider, id) { return { provider, id, name: id, context: { contextWindow: 32768 } }; }
      async *stream(options) {
        if (options.purpose !== 'compaction') {
          yield { type: 'text-delta', index: 0, text: 'Synthetic review remains read-only.' };
          yield { type: 'finish', reason: { kind: 'stop' } };
          return;
        }
        const kind = finishes[calls.length];
        assert(kind, 'An unexpected compaction attempt started');
        calls.push(options);
        assert.equal(options.maxTokens, cap);
        assert.equal(options.provider, 'test-local');
        assert.equal(options.model, 'synthetic');
        assert.equal(options.sessionId, 'compaction-retry-' + name);
        assert(!options.signal?.aborted);
        if (kind === 'error') {
          yield { type: 'finish', reason: { kind, failure: { code: 'QA_NETWORK', message: 'synthetic provider failure' } } };
          return;
        }
        if (!empty) yield { type: 'text-delta', index: 0, text: kind === 'max-tokens' ? partial : complete };
        yield { type: 'finish', reason: { kind } };
        if (cancelAfterCap) abort.abort(new Error('synthetic cancel after cap'));
      }
    }
    llm.registerAdapter(['test-local'], new ScriptedAdapter());
    const engine = new BasicCompactionEngine(ctx, { auto, thresholdRatio: .25, retainTokens: 0, headroomTokens: 1024, maxTokens: cap });
    await ctx.plugin(AgentLoop, { agents: [] });
    handle = await ctx.agents.create({ sessionId: 'compaction-retry-' + name,
      agentOptions: { provider: 'test-local', model: 'synthetic', maxTokens: 512 } });
    const agent = handle.agent;
    const turn = async text => {
      agent.followup(createUserMessage({ source: { kind: 'user' }, content: [{ type: 'text', text }] }));
      await agent.whenIdle();
      assert.equal(agent.session.snapshotEvents().findLast(event => event.type === 'turn/end')?.data.reason.kind, 'completed');
    };
    await turn(intent + '\n' + 'A fictional audit note only for compaction tests.\n'.repeat(1700));
    assert.equal(calls.length, 0, 'Seed turn should not trigger compaction');
    const before = [...agent.session.surface.nodes];
    let result;
    let failure;
    if (auto) {
      await turn('Continue the same read-only review.');
    } else {
      try { result = await engine.compactNow(agent, abort.signal); }
      catch (error) { failure = error; }
    }
    const events = agent.session.snapshotEvents();
    const byType = type => events.filter(event => event.type === type);
    const expectedSuccess = finishes.at(-1) === 'stop' && !empty;
    assert.equal(calls.length, finishes.length);
    assert.equal(byType('compaction/start').length, 1);
    const end = byType('compaction/end');
    assert.equal(end.length, 1);
    assert.equal(end[0].data.compactionId, byType('compaction/start')[0].data.compactionId);
    assert.equal(byType('compaction/summary').length, Number(expectedSuccess));
    assert.equal(Boolean(end[0].data.error), !expectedSuccess);
    assert(!JSON.stringify(events).includes(partial), 'Partial summary must not reach the journal');
    if (expectedSuccess) {
      if (!auto) assert(result);
      assert.equal(byType('compaction/summary')[0].data.summary[0].text, complete);
      assert.equal(byType('user/message').filter(event => event.data.content.some(block => block.text?.includes(complete))).length, 1);
      assert.notDeepEqual(agent.session.surface.nodes, before);
    } else {
      assert(!result);
      assert(failure);
      assert.deepEqual(agent.session.surface.nodes, before);
      if (cancelAfterCap) assert.match(String(failure), /synthetic cancel after cap/);
      else if (empty) assert.match(String(failure.cause), /no text summary content/);
      else if (finishes.at(-1) === 'error') assert.match(String(failure.cause), /synthetic provider failure/);
      else {
        assert.equal(failure.cause?.code, 'MAX_TOKENS');
        assert.match(String(failure.cause), /summarization truncated at the token cap \(incomplete checkpoint\)/);
      }
    }
    if (calls.length === 2) {
      const { messages: first, ...firstOptions } = calls[0];
      const { messages: second, ...secondOptions } = calls[1];
      assert.deepEqual(secondOptions, firstOptions);
      assert.deepEqual(second.slice(0, -1), first.slice(0, -1));
      assert(first.some(message => message.content.some(block => block.text?.includes(intent))));
      assert(!JSON.stringify(second).includes(partial));
      const instruction = second.at(-1).content[0].text;
      assert(instruction.startsWith(first.at(-1).content[0].text));
      assert.match(instruction, /at most 1024 output tokens/);
      assert.match(instruction, /latest direct user request and what it authorizes changing/);
    }
    console.log(JSON.stringify({ case: name, calls: calls.length, checkpoints: byType('compaction/summary').length,
      ...(failure ? { error: failure.cause?.code ?? failure.message } : {}) }));
  } finally {
    if (handle) await handle.dispose();
    await ctx.fiber.dispose();
    await rm(dir, { recursive: true, force: true });
  }
}

if (mode === 'baseline') {
  await exercise('baseline-max-tokens', ['max-tokens']);
} else {
  await exercise('normal', ['stop']);
  await exercise('shorter-retry', ['max-tokens', 'stop']);
  await exercise('automatic-pressure-retry', ['max-tokens', 'stop'], { auto: true });
  await exercise('two-caps', ['max-tokens', 'max-tokens']);
  await exercise('provider-error', ['error']);
  await exercise('cancel-after-cap', ['max-tokens'], { cancelAfterCap: true });
  await exercise('empty-retry', ['max-tokens', 'stop'], { empty: true });
}
