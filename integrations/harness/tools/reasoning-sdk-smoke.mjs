import assert from 'node:assert/strict';
import { once } from 'node:events';
import { createServer } from 'node:http';
import { Context } from '@deepseek-ai/cordis';
import { LlmRuntime } from '@deepseek-ai/dsh-llm';
import { apply, Config } from '@deepseek-ai/dsh-llm-pi-ai';
import { SessionStore } from '@deepseek-ai/dsh-session';
import { SessionProjectionRegistry } from '@deepseek-ai/dsh-session-projection';
import { modelPolicy, upgradeModelPolicy, COMPACTION_POLICY } from '/opt/harness/model-policy.mjs';
import { registerCompactionCalls } from '/opt/harness/node_modules/@ai-gateway/harness-ui/compaction-calls.mjs';
import { modelsFor } from '/qa/reasoning-fixture-models.mjs';

const role = process.argv[2];
const expected = modelsFor(role);
const provider = 'ollama-local';
const requests = [];
process.env.HARNESS_SYNTHETIC_MODEL_KEY = 'synthetic-only';
const server = createServer(async (req, res) => {
  let bytes = '';
  for await (const chunk of req) bytes += chunk;
  const body = JSON.parse(bytes);
  requests.push({ path: req.url, body });
  res.writeHead(200, { 'Content-Type': 'text/event-stream' });
  const send = (delta, finish_reason) => res.write(`data: ${JSON.stringify({
    id: 'synthetic', object: 'chat.completion.chunk', model: body.model,
    choices: [{ index: 0, delta, finish_reason }],
  })}\n\n`);
  send({ role: 'assistant', content: 'Synthetic response.' }, null);
  send({}, 'stop');
  res.end('data: [DONE]\n\n');
});
server.listen(0, '127.0.0.1');
await once(server, 'listening');
try {
  const defaults = modelPolicy(expected);
  const base = {
    api: 'openai-completions', baseURL: `http://127.0.0.1:${server.address().port}/v1`,
    apiKeyEnv: 'HARNESS_SYNTHETIC_MODEL_KEY',
    compat: { supportsDeveloperRole: false, maxTokensField: 'max_tokens' },
    retryPolicy: { mode: 'normal', maxRetries: 0 },
  };
  const legacy = [{ id: 'llm-pi-ai', config: { providers: { [provider]: {
    ...base, models: defaults.map(({ reasoningEfforts, compat, ...model }) => model),
  } } } }, { id: 'compaction-basic', config: COMPACTION_POLICY }];
  const profiles = [
    { ...base, models: defaults },
    upgradeModelPolicy(legacy, defaults)[0].config.providers[provider],
  ];
  assert.deepEqual(profiles[1], profiles[0]);
  // Both entry-point configurations are identical; exercise their shared wire behavior.
  const ctx = new Context();
  try {
    const llm = new LlmRuntime(ctx);
    const sessions = new SessionStore(ctx);
    new SessionProjectionRegistry(ctx);
    const agent = { session: sessions.create('reasoning-fixture') };
    const lease = { release: async () => {} };
    await ctx.plugin({ inject: ['llm', 'sessionProjections'], apply: scope => {
      registerCompactionCalls(scope, { model: async () => () => {} }, () => ({ agent, lease }));
    } });
    await ctx.plugin({ inject: ['llm'], apply: scope => apply(scope, Config({ providers: { [provider]: profiles[1] } })) });
    assert.deepEqual((await llm.listModels(provider)).map(model => model.id), expected.map(model => model.id));

    async function call(model, reasoningEffort, purpose, maxTokens = 65536) {
      const before = requests.length;
      const chunks = [];
      for await (const chunk of llm.stream({
        provider, model, reasoningEffort, purpose, sessionId: agent.session.id, maxTokens,
        messages: [{ role: 'user', content: [{ type: 'text', text: 'Synthetic prompt.' }] }],
      })) chunks.push(chunk);
      assert.equal(chunks.at(-1)?.reason.kind, 'stop', JSON.stringify(chunks.at(-1)));
      assert.equal(requests.length, before + 1);
      const { path, body } = requests.at(-1);
      assert.equal(path, '/v1/chat/completions');
      assert.equal(body.model, model);
      assert.equal(body.max_tokens, maxTokens);
      for (const field of ['reasoning', 'thinking', 'enable_thinking']) assert(!Object.hasOwn(body, field));
      return body;
    }

    for (const model of expected) {
      const info = await llm.resolveModelInfo(provider, model.id);
      assert.equal(info.context.contextWindow, model.contextWindow ?? 131072);
      assert.equal(info.defaultMaxTokens, model.maxTokens ?? 65536);
      assert.deepEqual(info.reasoning.efforts.map(effort => effort.id), model.levels);
      assert.equal(info.reasoning.defaultEffort, undefined);
      if (model.levels.length === 2) assert.deepEqual(info.reasoning.efforts.map(effort => effort.name), ['Off', 'On']);
      assert(!Object.hasOwn(await call(model.id), 'reasoning_effort'), 'Default must remain provider-owned');
      for (const level of model.levels) {
        assert.equal((await call(model.id, level)).reasoning_effort, level === 'off' ? 'none' : level);
      }
      assert.equal((await call(model.id, model.levels.at(-1), 'compaction', 8192)).reasoning_effort, 'none');
    }
    console.log(JSON.stringify({ role, models: expected.length, verifiedRequests: requests.length, defaultUsesProvider: true, compactionWire: 'none' }));
  } finally { await ctx.fiber.dispose(); }
} finally {
  await new Promise(resolve => server.close(resolve));
}
