import { readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

export function enableDocumentWrap(source) {
  const rules = [
    [/((?:split:\s*true,\s*)wrap:\s*)(?:false|true)(,\s*navigated:\s*revision)/g, '$1true$2', 'review state'],
    [/(const wrap = state\?\.wrap )=== true/g, '$1!== false', 'review initial render'],
    [/(state,\s*split:\s*false,\s*wrap:\s*)(?:false|true)(,\s*t,\s*retry:)/g, '$1true$2', 'inline diff preview'],
  ];
  for (const [pattern, replacement, label] of rules) {
    const matches = [...source.matchAll(pattern)];
    if (matches.length === 1) { source = source.replace(pattern, replacement); continue; }
    if (label === 'review initial render' && source.includes('const wrap = state?.wrap !== false')) continue;
    throw new Error(`Changes preview ${label} was not found unambiguously`);
  }
  return source;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const path = process.argv[2];
  if (!path) throw new Error('Missing document preview client path');
  const before = await readFile(path, 'utf8');
  const after = enableDocumentWrap(before);
  if (before !== after) await writeFile(path, after, 'utf8');
}
