import { createHash } from 'node:crypto';
import { readFile, readdir, writeFile, unlink, access } from 'node:fs/promises';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

export async function rehashFrontend(dist) {
  const assets = join(dist, 'assets');
  const names = await readdir(assets);
  const entries = names.filter(name => /^index-[A-Za-z0-9_-]+\.js$/.test(name));
  if (entries.length !== 1) throw new Error('Ambiguous frontend entry asset');
  const oldName = entries[0], oldPath = join(assets, oldName);
  if (names.includes(oldName + '.gz') || names.includes(oldName + '.br')) throw new Error('Compressed entry must be rebuilt too');
  const source = await readFile(oldPath, 'utf8');
  // Normalize the entry's own URL so hashing remains stable after renaming it.
  const fingerprint = createHash('sha256').update(source.replaceAll(oldName, '__GATEWAY_FRONTEND_ENTRY__')).digest('hex').slice(0, 16);
  const newName = `index-gw-${fingerprint}.js`;
  if (newName === oldName) return { name: oldName, changed: false };
  const newPath = join(assets, newName);
  try { await access(newPath); throw new Error('Frontend fingerprint target already exists'); }
  catch (error) { if (error.code !== 'ENOENT') throw error; }
  const plan = [];
  async function collect(folder) {
    for (const entry of await readdir(folder, { withFileTypes: true })) {
      const file = join(folder, entry.name);
      if (entry.isSymbolicLink()) throw new Error('Unexpected frontend symlink');
      if (entry.isDirectory()) { await collect(file); continue; }
      if (!entry.isFile() || !/\.(?:js|html|css|json|map|webmanifest)$/.test(entry.name)) continue;
      const before = await readFile(file, 'utf8');
      if (before.includes(oldName)) plan.push({ file, after: before.replaceAll(oldName, newName) });
    }
  }
  await collect(dist);
  if (!plan.some(item => item.file === join(dist, 'index.html'))) throw new Error('Frontend HTML entry reference missing');
  const entryPlan = plan.find(item => item.file === oldPath);
  await writeFile(newPath, entryPlan?.after ?? source);
  for (const item of plan) if (item.file !== oldPath) await writeFile(item.file, item.after);
  await unlink(oldPath);
  return { name: newName, changed: true, references: plan.length };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  console.log(JSON.stringify(await rehashFrontend(process.argv[2] ?? '/opt/harness/node_modules/@deepseek-ai/dsh-web-frontend/dist')));
}
