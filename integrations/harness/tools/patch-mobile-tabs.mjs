import { readFile, writeFile } from 'node:fs/promises';

const path = process.argv[2];
if (!path) throw new Error('Supply the conversation client bundle path');
const source = await readFile(path, 'utf8');
const previous = 'Math.max(1, Math.floor((row.clientWidth - 48) / 120))';
const updated = 'Math.max(1, row.clientWidth < 480 ? Math.min(3, Math.floor((row.clientWidth - 48) / 72)) : Math.floor((row.clientWidth - 48) / 120))';
if (!source.includes(updated)) {
  if (source.split(previous).length !== 2) throw new Error('Conversation tab layout changed; review before patching.');
  await writeFile(path, source.replace(previous, updated));
}
