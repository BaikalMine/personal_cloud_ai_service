import { readFile, writeFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';

const before = `...diffBody.card,
					labels: diffLabels,
					maxLines: 9,`;
const after = `...diffBody.card,
					labels: diffLabels,
					maxLines: 300,`;

export function patchDiffPreview(source) {
  const oldCount = source.split(before).length - 1;
  const newCount = source.split(after).length - 1;
  if (oldCount === 0 && newCount === 1) return source;
  if (oldCount !== 1 || newCount !== 0) throw new Error('Unexpected Harness diff renderer; update not applied');
  return source.replace(before, after);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const path = process.argv[2];
  if (!path) throw new Error('Supply the Harness tool client path');
  const original = await readFile(path, 'utf8');
  const updated = patchDiffPreview(original);
  if (updated !== original) await writeFile(path, updated);
}
