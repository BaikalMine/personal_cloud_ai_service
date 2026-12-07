import {readFileSync,writeFileSync} from 'node:fs';
import {join} from 'node:path';
import {CHAT_MEMORY_SOURCE} from './chat-memory-runtime.mjs';

const root=process.argv[2]??'/opt/harness/node_modules/@deepseek-ai';
const sourceKind=JSON.stringify(CHAT_MEMORY_SOURCE);
const oldMnemon='(message.source?.kind === "dsh-mnemon" && message.content[0]?.type === "text" && message.content[0].text.trimStart().startsWith("MNEMON RUNTIME MEMORY SNAPSHOT"))';
const patches=[
  ['dsh-compaction-basic',
    '.filter((message) => message !== null);\n\treturn {',
    `.filter((message) => message !== null && message.source?.kind !== ${sourceKind} && !${oldMnemon});\n\treturn {`],
  ['dsh-session',
    'const seed = options?.seed;\n\t\tconst meta = options?.meta;',
    `// Strip automatic memory bodies from new session seeds. Same-session restore returns above.
		const seed = options?.seed?.map((event) => event.type === "user/message" && event.data.source?.kind === ${sourceKind}
			? { ...event, data: { ...event.data, source: { kind: ${sourceKind}, form: "cleared" }, content: [{ type: "text", text: "No active chat_memory snapshot. Earlier snapshots are not current." }] } }
			: event);
		const meta = options?.meta;`],
  ['dsh-session',
    'if (msg) this.derived.push(msg);',
    `if (msg && !(msg.source?.kind === ${sourceKind} && msg.source.form === "cleared") && !${oldMnemon.replaceAll('message.','msg.')}) this.derived.push(msg);`],
];
const updates = new Map();
for(const [pkg,anchor,replacement] of patches) {
  const path=join(root,pkg,'lib','index.js'), source=updates.get(path)??readFileSync(path,'utf8');
  if(source.includes(replacement)) continue;
  if(source.split(anchor).length!==2) throw new Error(`Unsupported ${pkg} chat memory runtime contract`);
  updates.set(path,source.replace(anchor,replacement));
}
for(const [path,value] of updates) writeFileSync(path,value);
