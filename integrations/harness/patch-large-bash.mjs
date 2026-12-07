import { readFile, writeFile } from 'node:fs/promises';
const path = process.argv[2] ?? '/opt/harness/node_modules/@deepseek-ai/dsh-bash-local/lib/index.js';
const source = await readFile(path, 'utf8');
const before = '\tasync execute(spec) {\n\t\treturn this.executeArgv(spec, [\n\t\t\t"bash",\n\t\t\t"-c",\n\t\t\tspec.command\n\t\t]);\n\t}';
const after = before.replace('\n\t\treturn', '\n\t\tif (Buffer.byteLength(spec.command, "utf8") > 49152) return (await import("/opt/harness/large-bash-transport.mjs")).executeLargeBash(this, spec);\n\t\treturn');
if (source.split(before).length !== 2) throw new Error('Unexpected Bash executor implementation');
await writeFile(path, source.replace(before, after));
