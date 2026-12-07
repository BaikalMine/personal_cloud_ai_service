import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { dirname, resolve } from 'node:path';
const root=resolve(dirname(fileURLToPath(import.meta.url)),'..');
for(const [script,...args] of [
  ['tools/patch-koffi-musl.mjs'],
  ['tools/patch-task-session.mjs'],
  ['patch-local-model-fetch.mjs'],
  ['patch-large-bash.mjs'],
  ['patch-durable-compact.mjs'],
  ['tools/patch-auto-continue.mjs','/opt/harness/node_modules/@deepseek-ai/dsh-agent-loop/lib/index.js'],
  ['tools/patch-inbox-admission.mjs','/opt/harness/node_modules/@deepseek-ai/dsh-agent-loop/lib/index.js'],
  ['ui/patch-skill-references.mjs'],
  ['ui/patch-read-continuation.mjs'],
  ['ui/patch-compaction.mjs'],
]) {
  const result=spawnSync(process.execPath,[resolve(root,script),...args],{stdio:'inherit'});
  if(result.status!==0)throw Error(`Harness runtime patch failed: ${script}`);
  console.log(`Applied ${script}`);
}
