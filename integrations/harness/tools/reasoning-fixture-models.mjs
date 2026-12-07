export const models = [
  { id: 'huihui_ai/gemma-4-abliterated:31b', name: 'Gemma 31B', levels: ['off', 'medium'] },
  { id: 'huihui_ai/gemma-4-abliterated:e4b', name: 'Gemma E4B', levels: ['off', 'medium'] },
  { id: 'huihui_ai/Qwen3.8-abliterated:27b-q6_K', name: 'Qwen 27B', contextWindow: 131072, levels: ['off', 'low', 'medium', 'xhigh'] },
  { id: 'qwen4-uncensored:35b-a3b-q6-k', name: 'Qwen4 128K', contextWindow: 131072, maxTokens: 65536, levels: ['off', 'low', 'medium', 'high', 'xhigh', 'max'] },
  { id: 'qwen4-uncensored:35b-a3b-q6-k-256k', name: 'Qwen4 256K', contextWindow: 262144, maxTokens: 65536, levels: ['off', 'low', 'medium', 'high', 'xhigh', 'max'] },
];

export function modelsFor(role) {
  if (!['admin', 'users'].includes(role)) throw new Error('Expected admin or users fixture');
  return models.slice(0, role === 'admin' ? 5 : 3);
}
