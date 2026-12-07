import { readFile } from 'node:fs/promises';

const source = await readFile(process.argv[2], 'utf8');
const entries = {};
for (const block of source.matchAll(/(?:var en\$\d+|const en) = \{([\s\S]*?)\n\s*\};/g)) {
  for (const item of block[1].matchAll(/^\s*("(?:[^"\\]|\\.)+"):\s*("(?:[^"\\]|\\.)*")\s*,?\s*$/gm)) {
    entries[JSON.parse(item[1])] = JSON.parse(item[2]);
  }
}
if (Object.keys(entries).length < 100) throw new Error('Mnemon locale layout changed; review the plugin before updating translations.');
process.stdout.write(JSON.stringify({ mnemon:entries }, null, 2) + '\n');
