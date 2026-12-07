import { readFile,writeFile } from 'node:fs/promises';
const path=process.argv[2]??'/opt/harness/node_modules/@deepseek-ai/dsh-command-compact/lib/index.js';
const source=await readFile(path,'utf8');
const before='const operation = executeCompact(ctx, invocation);';
const after='const operation = executeCompact(ctx, { ...invocation, signal: AbortSignal.timeout(15 * 60 * 1000) });';
if(source.split(before).length!==2)throw Error('Unexpected compact command implementation');
await writeFile(path,source.replace(before,after));
