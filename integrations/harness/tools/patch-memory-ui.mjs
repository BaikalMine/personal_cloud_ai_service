import { readFile, writeFile } from 'node:fs/promises';
const path='/opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs';
let source=await readFile(path,'utf8');
if(!source.includes("import { registerChatMemoryHttp }")) {
  const anchor="import { registerChatMemoryTools } from './chat-memory-tools.mjs';";
  if(source.split(anchor).length!==2)throw Error('Unsupported memory registration');
  source=source.replace(anchor,anchor+"\nimport { registerChatMemoryHttp } from './chat-memory-http.mjs';");
}
if(!source.includes('scope => registerChatMemoryHttp(scope)')) {
  const anchor="  ctx.inject(['connection', 'sessions', 'fs', 'workingDirectory'], scope => registerWorkspaceFiles(scope));";
  if(source.split(anchor).length!==2)throw Error('Unsupported HTTP registration');
  source=source.replace(anchor,anchor+"\n  ctx.inject(['connection', 'sessions', 'workingDirectory'], scope => registerChatMemoryHttp(scope));");
}
await writeFile(path,source);
if(!source.includes("import { registerGoalContext }")) {
  const anchor="import { registerChatMemoryTools } from './chat-memory-tools.mjs';";
  if(source.split(anchor).length!==2)throw Error('Unsupported goal registration');
  source=source.replace(anchor,anchor+"\nimport { registerGoalContext } from './goal-context.mjs';");
}
if(!source.includes('scope => registerGoalContext(scope)')) {
  const anchor='  await registerChatMemoryTools(ctx);';
  if(source.split(anchor).length!==2)throw Error('Unsupported goal context registration');
  source=source.replace(anchor,anchor+"\n  ctx.inject(['goals', 'systemPrompt'], scope => registerGoalContext(scope));");
}
await writeFile(path,source);
