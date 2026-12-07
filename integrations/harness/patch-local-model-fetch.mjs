import { readFile, writeFile } from 'node:fs/promises';

const target = process.argv[2] ?? '/opt/harness/node_modules/@deepseek-ai/dsh-llm-pi-ai/lib/index.js';
const before = await readFile(target, 'utf8');
const anchor = '\t\t\t\t\t...profileOptions(profile, reasoning, apiKey),';
const replacement = `${anchor}\n\t\t\t\t\t...(options.provider === "ollama-local" ? { fetch: localModelFetch } : {}),`;
if (before.split(anchor).length !== 2 || before.includes('localModelFetch')) throw new Error('Unexpected pi-ai adapter version');
await writeFile(target, `import { localModelFetch } from '/opt/harness/local-model-fetch.mjs';\n${before.replace(anchor, replacement)}`);
