import { FileSystemSkillProvider } from '/opt/harness/node_modules/@deepseek-ai/dsh-skill-filesystem/lib/index.js';
const warnings = [];
const provider = new FileSystemSkillProvider({ get() {}, logger:{ warn: value => warnings.push(value) } },
  { invalidate() {}, signal:new AbortController().signal }, { watch:false });
try {
  const observation = await provider.list({ cwd:'/workspace' });
  const catalog = Array.isArray(observation) ? observation : observation.candidates;
  const candidate = catalog.find(item => item.name === 'story-writing');
  const definition = candidate && await provider.get(candidate, { signal:new AbortController().signal });
  console.log(JSON.stringify({ found:!!candidate, modelInvocable:definition?.invocation?.modelInvocable, userInvocable:definition?.invocation?.userInvocable,
    warnings:warnings.filter(value => value.includes('story-writing')) }));
} finally { await provider.dispose(); }
