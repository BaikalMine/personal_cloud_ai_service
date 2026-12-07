import { readFileSync, writeFileSync } from 'node:fs';
import { GEMMA_BOOLEAN_MODEL_IDS, OLLAMA_REASONING_MODEL_IDS } from './model-policy.mjs';

const pkg = '/opt/harness/node_modules/@deepseek-ai/dsh-llm-pi-ai';
if (JSON.parse(readFileSync(pkg + '/package.json', 'utf8')).version !== '0.2.3-alpha.3') {
  throw new Error('Review the Ollama reasoning patch for this Harness SDK version');
}
const path = pkg + '/lib/index.js';
const source = readFileSync(path, 'utf8');
const anchor = [
  'function reasoningInfo(model, defaultLevel) {',
  '\tif (!model.reasoning) return {};',
  '\treturn { reasoning: {',
  '\t\tefforts: getSupportedThinkingLevels(model).map((level) => ({',
  '\t\t\tid: brandString(level),',
  '\t\t\tname: `\${level.charAt(0).toUpperCase()}\${level.slice(1)}`',
].join('\n');
const dispatch = '\t\t\t\t\t...profileOptions(profile, reasoning, apiKey),';
if (source.split(anchor).length !== 2 || source.split(dispatch).length !== 2) {
  throw new Error('Unexpected Harness SDK reasoning label or dispatch anchor');
}

// Keep native selection IDs unchanged; only the boolean Gemma toggle gets a new label.
const patched = anchor
  .replace('\treturn { reasoning: {', [
    '\tconst levels = getSupportedThinkingLevels(model);',
    '\tconst booleanThinking = model.provider === "ollama-local" &&',
    `\t\t${JSON.stringify(GEMMA_BOOLEAN_MODEL_IDS)}.includes(model.id) &&`,
    '\t\tlevels.length === 2 && model.thinkingLevelMap?.off === "none" && model.thinkingLevelMap?.medium === "medium";',
    '\treturn { reasoning: {',
  ].join('\n'))
  .replace('efforts: getSupportedThinkingLevels(model).map', 'efforts: levels.map')
  .replace('name: `', 'name: booleanThinking && level === "medium" ? "On" : `');

// pi-ai applies the off mapping even when streamSimple received no explicit effort.
const preserveDefault = [
  dispatch,
  '\t\t\t\t\t...(reasoning === void 0 && model.provider === "ollama-local" && model.api === "openai-completions" &&',
  `\t\t\t\t\t\t${JSON.stringify(OLLAMA_REASONING_MODEL_IDS)}.includes(model.id) &&`,
  '\t\t\t\t\t\tmodel.compat?.thinkingFormat === "openai" && model.thinkingLevelMap?.off === "none" ? {',
  '\t\t\t\t\t\tonPayload(payload) {',
  '\t\t\t\t\t\t\tif (payload?.reasoning_effort !== "none") return payload;',
  '\t\t\t\t\t\t\tconst { reasoning_effort, ...rest } = payload;',
  '\t\t\t\t\t\t\treturn rest;',
  '\t\t\t\t\t\t}',
  '\t\t\t\t\t} : {}),',
].join('\n');
writeFileSync(path, source.replace(anchor, () => patched).replace(dispatch, () => preserveDefault));
