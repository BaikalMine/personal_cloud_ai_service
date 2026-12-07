import assert from 'node:assert/strict';
import test from 'node:test';
import { COMPACTION_POLICY, LOCAL_STREAM_IDLE_TIMEOUT_MS, modelPolicy, upgradeModelPolicy, QWEN_Q6, QWEN_Q8 } from './model-policy.mjs';

const models = modelPolicy([{ id: 'model', name: 'Model' }]);
test('local stream timeout migrates only the previous default and preserves custom values', () => {
  assert.equal(LOCAL_STREAM_IDLE_TIMEOUT_MS, 3600000);
  for (const value of [300000, 900000, 3600000, 60000, 1200000, undefined]) {
    const patch = [{ id: 'llm-pi-ai', config: { providers: { 'ollama-local': { streamIdleTimeoutMs: value, models: [{ ...models[0] }] } } } },
      { id: 'compaction-basic', config: { ...COMPACTION_POLICY } }];
    const next = upgradeModelPolicy(patch, models);
    assert.equal(next[0].config.providers['ollama-local'].streamIdleTimeoutMs, [300000, 900000].includes(value) ? LOCAL_STREAM_IDLE_TIMEOUT_MS : value);
    assert.equal(patch[0].config.providers['ollama-local'].streamIdleTimeoutMs, value);
    assert.deepEqual(upgradeModelPolicy(next, models), next);
  }
});
test('retired Qwen weights migrate with tuning and the local default preserved', () => {
  const patch = [{ id: 'llm-pi-ai', config: { providers: {
    'ollama-local': { models: [{ id: QWEN_Q8, name: 'Qwen Q8', contextWindow: 65536, maxTokens: 8192 }] },
    other: { models: [{ id: QWEN_Q8 }] },
  } } }, { id: 'agent-default-model', config: { provider: 'ollama-local', model: QWEN_Q8 } }];
  const policies = modelPolicy([{ id: QWEN_Q6, name: 'Qwen 27B Q6' }]);
  const next = upgradeModelPolicy(patch, policies);
  assert.deepEqual(next[0].config.providers['ollama-local'].models, [
    { id: QWEN_Q6, name: 'Qwen 27B Q6', contextWindow: 65536, maxTokens: 8192,
      reasoningEfforts: { off: 'none', low: 'low', medium: 'medium', xhigh: 'xhigh' },
      compat: { supportsReasoningEffort: true, thinkingFormat: 'openai' } },
  ]);
  assert.equal(next[1].config.model, QWEN_Q6);
  assert.deepEqual(next[0].config.providers.other, patch[0].config.providers.other);
  assert.equal(patch[1].config.model, QWEN_Q8);
  assert.deepEqual(upgradeModelPolicy(next, policies), next);
});
test('existing Q6 tuning wins over the retired duplicate', () => {
  const q6 = { id: QWEN_Q6, name: 'Custom Q6', contextWindow: 65536, maxTokens: 12000 };
  const patch = [{ id: 'llm-pi-ai', config: { providers: { 'ollama-local': {
    models: [{ id: QWEN_Q8 }, q6],
  } } } }];
  const next = upgradeModelPolicy(patch, modelPolicy([{ id: QWEN_Q6, name: 'Qwen 27B Q6' }]));
  const [migrated] = next[0].config.providers['ollama-local'].models;
  assert.equal(next[0].config.providers['ollama-local'].models.length, 1);
  assert.deepEqual({ ...migrated, reasoningEfforts: undefined, compat: undefined },
    { ...q6, reasoningEfforts: undefined, compat: undefined });
});
test('long-context default reserves room for answer, compaction and recent history', () => {
  assert.equal(models[0].contextWindow, 131072);
  assert.equal(models[0].maxTokens, 65536);
  assert.equal(Math.floor(Math.min(131072 * COMPACTION_POLICY.thresholdRatio,
    131072 - 65536 - COMPACTION_POLICY.headroomTokens)), 57344);
  assert.equal(COMPACTION_POLICY.retainTokens,24576);
});
test('explicit large-model budgets are supported', () => {
  assert.equal(modelPolicy([{ id: 'large', name: 'Large', contextWindow: 262144, maxTokens: 65536 }])[0].maxTokens, 65536);
});
test('Qwen4 has 128K and 256K profiles and no 1M exception', () => {
  const standard = { id: 'qwen4-uncensored:35b-a3b-q6-k', name: 'Qwen4', contextWindow: 131072, maxTokens: 65536 };
  const extended = { ...standard, id: standard.id + '-256k', contextWindow: 262144 };
  assert.deepEqual(modelPolicy([standard, extended]).map(m => [m.contextWindow, m.maxTokens, m.input]), [
    [131072, 65536, ['text', 'image']], [262144, 65536, ['text', 'image']],
  ]);
  assert.throws(() => modelPolicy([{ ...standard, id: standard.id + '-1m', contextWindow: 1048576 }]));
});
test('invalid budgets and duplicate identities fail before startup', () => {
  for (const values of [[], [{ id: 'x', name: 'X', contextWindow: '131072' }],
    [{ id: 'x', name: 'X', maxTokens: 131072 }], [{ id: 'x', name: 'X', maxTokens: -1 }],
    [{ id: 'x', name: 'X' }, { id: 'x', name: 'Y' }]]) assert.throws(() => modelPolicy(values));
});
test('migration is scoped, detached and idempotent', () => {
  const patch = [{ id: 'llm-pi-ai', config: { unrelated: true, providers: {
    other: { unchanged: true }, 'ollama-local': { compat: { custom: true }, models: [
      { id: 'model', contextWindow: 16384, maxTokens: 4096, reasoning: true },
      { id: 'custom', contextWindow: 16384, maxTokens: 4096 },
    ] },
  } } }, { id: 'user-plugin', config: { value: 123 } }];
  const next = upgradeModelPolicy(patch, models);
  assert.equal(patch[0].config.providers['ollama-local'].models[0].maxTokens, 4096);
  assert.equal(next[0].config.providers['ollama-local'].models[0].maxTokens, 65536);
  assert.equal(next[0].config.providers['ollama-local'].models[0].reasoning, true);
  assert.deepEqual(next[0].config.providers.other, patch[0].config.providers.other);
  assert.deepEqual(next[0].config.providers['ollama-local'].models[1], patch[0].config.providers['ollama-local'].models[1]);
  assert.deepEqual(next[1], patch[1]);
  assert.deepEqual(upgradeModelPolicy(next, models), next);
});
test('explicit user budgets and compaction settings are never overwritten', () => {
  const patch = [{ id: 'llm-pi-ai', config: { providers: { 'ollama-local': { models: [
    { id: 'model', contextWindow: 65536, maxTokens: 8192 },
  ] } } } }, { id: 'compaction-basic', config: { auto: false } }];
  assert.deepEqual(upgradeModelPolicy(patch, models), patch);
  assert.throws(() => upgradeModelPolicy([...patch, patch[0]], models));
});

test('new integration models are registered without replacing existing tuning', () => {
  const patch=[{id:'llm-pi-ai',config:{providers:{'ollama-local':{models:[{id:'model',contextWindow:65536,maxTokens:8192}]}}}},
    {id:'compaction-basic',config:{auto:false}}];
  const policies=modelPolicy([{id:'model',name:'Model'},{id:'q6',name:'Q6'}]);
  const next=upgradeModelPolicy(patch,policies);
  assert.equal(patch[0].config.providers['ollama-local'].models.length,1);
  assert.deepEqual(next[0].config.providers['ollama-local'].models[0],patch[0].config.providers['ollama-local'].models[0]);
  assert.deepEqual(next[0].config.providers['ollama-local'].models[1],policies[1]);
  assert.deepEqual(upgradeModelPolicy(next,policies),next);
});

test('only the integration-owned long-context compaction default is migrated',()=>{
 const base=[{id:'llm-pi-ai',config:{providers:{'ollama-local':{models:[...models]}}}},{id:'compaction-basic',config:{auto:true,thresholdRatio:0.8,headroomTokens:8192,retainTokens:16384,maxTokens:8192}}];
 assert.deepEqual(upgradeModelPolicy(base,models)[1].config,COMPACTION_POLICY);
 assert.equal(base[1].config.thresholdRatio,0.8);
 base[1].config.thresholdRatio=0.7;
 assert.deepEqual(upgradeModelPolicy(base,models)[1].config,base[1].config);
});

test('reasoning migration preserves explicit capabilities, preferences and compat at both scopes', () => {
  const enabled = { id: QWEN_Q6, reasoningEfforts: { off: 'none', xhigh: 'xhigh' }, compat: { supportsReasoningEffort: false } };
  const disabled = { id: 'huihui_ai/gemma-4-abliterated:31b', reasoningEfforts: false };
  const unknown = { id: 'my-model', reasoningEfforts: { high: 'custom' } };
  const newModel = { id: 'qwen4-uncensored:35b-a3b-q6-k', name: 'Qwen4' };
  const policies = modelPolicy([enabled, disabled, newModel].map(m => ({ name: m.id, ...m })));
  const modelList = [enabled, disabled, unknown];
  const provider = { api: 'openai-completions', reasoning: 'xhigh', compat: { thinkingFormat: 'qwen' }, models: modelList };
  const agentDefault = { provider: 'ollama-local', model: enabled.id, reasoningEffort: 'xhigh' };
  const patch = [{ id: 'llm-pi-ai', config: { providers: { 'ollama-local': provider } } },
    { id: 'agent-default-model', config: agentDefault }];
  const snapshot = structuredClone(patch);
  const next = upgradeModelPolicy(patch, policies);
  const migrated = next[0].config.providers['ollama-local'];
  assert.deepEqual(migrated.models.slice(0, 3), modelList);
  assert.deepEqual(migrated.models[3].compat, { supportsReasoningEffort: true });
  assert.deepEqual(migrated.compat, provider.compat);
  assert.equal(migrated.reasoning, 'xhigh');
  assert.deepEqual(next[1].config, agentDefault);
  assert.deepEqual(patch, snapshot);
  assert.deepEqual(upgradeModelPolicy(next, policies), next);
});
