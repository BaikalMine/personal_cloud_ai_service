export const DEFAULT_CONTEXT_WINDOW = 131072;
export const DEFAULT_MAX_TOKENS = 65536;
// Local tool-call arguments may arrive as one buffered event. Allow the native
// executor's one-hour request budget; caller cancellation remains authoritative.
export const LOCAL_STREAM_IDLE_TIMEOUT_MS = 3600000;
export const QWEN_Q8 = 'huihui_ai/Qwen3.8-abliterated:27b-q8_0';
export const QWEN_Q6 = 'huihui_ai/Qwen3.8-abliterated:27b-q6_K';
export const GEMMA_BOOLEAN_MODEL_IDS = Object.freeze([
  'huihui_ai/gemma-4-abliterated:31b',
  'huihui_ai/gemma-4-abliterated:e4b',
]);
const QWEN4_LEVELS = { off: 'none', low: 'low', medium: 'medium', high: 'high', xhigh: 'xhigh', max: 'max' };
// Ollama /api/show capabilities for the managed tags. Default remains Ollama's.
const REASONING_EFFORTS = new Map([
  ...GEMMA_BOOLEAN_MODEL_IDS.map(id => [id, { off: 'none', medium: 'medium' }]),
  [QWEN_Q6, { off: 'none', low: 'low', medium: 'medium', xhigh: 'xhigh' }],
  ['qwen4-uncensored:35b-a3b-q6-k', QWEN4_LEVELS],
  ['qwen4-uncensored:35b-a3b-q6-k-256k', QWEN4_LEVELS],
]);
export const OLLAMA_REASONING_MODEL_IDS = Object.freeze([...REASONING_EFFORTS.keys()]);
const REASONING_COMPAT = { supportsReasoningEffort: true, thinkingFormat: 'openai' };
export const COMPACTION_POLICY = Object.freeze({
  auto: true, thresholdRatio: 0.6, headroomTokens: 8192,
  retainTokens: 24576, maxTokens: 8192,
});

export function modelPolicy(models) {
  if (!Array.isArray(models) || !models.length) throw new Error('Missing Harness models');
  const ids = new Set();
  return models.map(model => {
    if (!model || typeof model.id !== 'string' || !model.id.trim() ||
        typeof model.name !== 'string' || !model.name.trim() || ids.has(model.id)) {
      throw new Error('Invalid or duplicate Harness model');
    }
    ids.add(model.id);
    const contextWindow = model.contextWindow ?? DEFAULT_CONTEXT_WINDOW;
    const maxTokens = model.maxTokens ?? DEFAULT_MAX_TOKENS;
    if (!Number.isSafeInteger(contextWindow) || contextWindow < 65536 || contextWindow > 262144 ||
        !Number.isSafeInteger(maxTokens) || maxTokens < 1 ||
        maxTokens + COMPACTION_POLICY.headroomTokens + COMPACTION_POLICY.retainTokens >= contextWindow) {
      throw new Error(`Invalid context/output budget for Harness model ${model.id}`);
    }
    const efforts = REASONING_EFFORTS.get(model.id);
    return {
      id: model.id, name: model.name, contextWindow, maxTokens, input: ['text', 'image'],
      ...(efforts ? { reasoningEfforts: { ...efforts }, compat: { ...REASONING_COMPAT } } : {}),
    };
  });
}

function addReasoningDefaults(provider, model, policy) {
  if (!policy.reasoningEfforts || (provider.api ?? 'openai-completions') !== 'openai-completions') return;
  if (!Object.hasOwn(model, 'reasoningEfforts')) {
    model.reasoningEfforts = { ...policy.reasoningEfforts };
  }
  if (!model.reasoningEfforts || model.compat === null) return;
  for (const [field, value] of Object.entries(REASONING_COMPAT)) {
    if (!Object.hasOwn(model.compat ?? {}, field) && !Object.hasOwn(provider.compat ?? {}, field)) {
      (model.compat ??= {})[field] = value;
    }
  }
}

// Change only integration-owned legacy defaults. Explicit user tuning stays intact.
export function upgradeModelPolicy(patch, models) {
  if (!Array.isArray(patch)) throw new Error('Invalid Harness profile patch');
  const next = structuredClone(patch);
  const rows = next.filter(row => row.id === 'llm-pi-ai');
  if (rows.length !== 1) throw new Error('Ambiguous Harness local provider patch');
  const provider = rows[0].config?.providers?.['ollama-local'];
  if (!Array.isArray(provider?.models)) throw new Error('Missing Harness local model settings');
  if ([300000, 900000].includes(provider.streamIdleTimeoutMs)) provider.streamIdleTimeoutMs = LOCAL_STREAM_IDLE_TIMEOUT_MS;
  const policies = new Map(models.map(model => [model.id, model]));
  if (policies.has(QWEN_Q6) && !policies.has(QWEN_Q8)) {
    const hasQ6 = provider.models.some(model => model.id === QWEN_Q6);
    provider.models = provider.models.filter(model => !hasQ6 || model.id !== QWEN_Q8)
      .map(model => model.id === QWEN_Q8 ? { ...model, id: QWEN_Q6, name: policies.get(QWEN_Q6).name } : model);
    for (const row of next) {
      if (row.id === 'agent-default-model' && row.config?.provider === 'ollama-local' && row.config.model === QWEN_Q8) {
        row.config.model = QWEN_Q6;
      }
    }
  }
  for (const model of provider.models) {
    const policy = policies.get(model.id);
    if (!policy) continue;
    if (model.contextWindow === 16384) model.contextWindow = policy.contextWindow;
    if (model.maxTokens === 4096) model.maxTokens = policy.maxTokens;
    addReasoningDefaults(provider, model, policy);
  }
  const existing = new Set(provider.models.map(model => model.id));
  for (const model of models) {
    if (existing.has(model.id)) continue;
    if (!model.reasoningEfforts) {
      provider.models.push(structuredClone(model));
      continue;
    }
    const { reasoningEfforts, compat, ...added } = structuredClone(model);
    addReasoningDefaults(provider, added, model);
    provider.models.push(added);
  }
  const compact = next.filter(row => row.id === 'compaction-basic');
  if (compact.length > 1) throw new Error('Ambiguous Harness compaction patch');
  if (compact.length === 0) next.push({ id: 'compaction-basic', config: { ...COMPACTION_POLICY } });
  else {
    const previous=compact[0].config;
    if (previous?.auto === true && previous.thresholdRatio === 0.8 && previous.headroomTokens === 8192 && previous.retainTokens === 16384 && previous.maxTokens === 8192 && Object.keys(previous).length === 5) {
      compact[0].config={...COMPACTION_POLICY};
    }
  }
  return next;
}
