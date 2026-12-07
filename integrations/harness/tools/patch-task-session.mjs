import { readFileSync, writeFileSync } from 'node:fs';

const file = process.argv[2] ?? '/opt/harness/node_modules/@deepseek-ai/dsh-llm-pi-ai/lib/index.js';
const original = readFileSync(file, 'utf8');
const call = original.includes('headers: requestHeaders(profile.headers, options, model.baseUrl, this.config.prepareHeaders)') ? 'requestHeaders(profile.headers, options, model.baseUrl, this.config.prepareHeaders)' : 'requestHeaders(profile.headers)';
const before = `headers: ${call}`;
const after = `headers: { ...${call},
            ...(process.env.HARNESS_TASK_RETENTION === "true" && options.provider === "ollama-local" && options.sessionId !== void 0
              ? { "X-AI-Harness-Session": String(options.sessionId) } : {}) }`;
if (original.split(before).length !== 2) throw new Error('Unsupported adapter layout for Harness task header');
// Only local Harness calls carry an internal session identity, not model input.
writeFileSync(file, original.replace(before, after));
