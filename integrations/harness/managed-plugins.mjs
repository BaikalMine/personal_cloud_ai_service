import { mkdir, readFile, readlink, rename, symlink, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';

export async function installManagedPlugins(profile, sourceRoot) {
  const plugins = ['dsh-context', '@michengai/dsh-skills-manager'];
  const path = join(profile, 'package.json');
  let manifest;
  try { manifest = JSON.parse(await readFile(path, 'utf8')); }
  catch (error) {
    if (error.code !== 'ENOENT') throw error;
    manifest = { name: 'dsh-profile-web', private: true, dependencies: {}, dsh: { profile: { bundles: ['@deepseek-ai/dsh-base', '@deepseek-ai/dsh-web-app'] } } };
  }
  if (!manifest.dependencies || typeof manifest.dependencies !== 'object' || Array.isArray(manifest.dependencies) ||
      !Array.isArray(manifest.dsh?.profile?.bundles)) throw new Error('Unsupported Harness plugin profile');
  const links = [];
  for (const name of plugins) {
    const source = join(sourceRoot, name), link = join(profile, 'node_modules', name);
    const target = `file:${source}`;
    if (manifest.dependencies[name] && manifest.dependencies[name] !== target) throw new Error(`Existing plugin conflict: ${name}`);
    await readFile(join(source, 'package.json'));
    try { if (await readlink(link) !== source) throw new Error(`Existing plugin link conflict: ${name}`); }
    catch (error) { if (error.code !== 'ENOENT') throw error; links.push({ source, link }); }
  }
  for (const { source, link } of links) { await mkdir(dirname(link), { recursive: true }); await symlink(source, link, 'dir'); }
  let changed = false;
  for (const name of plugins) {
    const value = `file:${join(sourceRoot, name)}`;
    if (manifest.dependencies[name] !== value) { manifest.dependencies[name] = value; changed = true; }
    if (!manifest.dsh.profile.bundles.includes(name)) { manifest.dsh.profile.bundles.push(name); changed = true; }
  }
  if (changed) {
    const tmp = `${path}.managed-${process.pid}.tmp`;
    await writeFile(tmp, `${JSON.stringify(manifest, null, 2)}\n`, { mode: 0o600, flag: 'wx' });
    await rename(tmp, path);
  }
}
