import { lstat, mkdir, readFile, readlink, rename, symlink, writeFile } from 'node:fs/promises';
import { join, resolve } from 'node:path';

export async function prepareMnemon(home, packageRoot = '/opt/mnemon-plugins/node_modules/dsh-mnemon') {
  if (!home || !home.startsWith('/')) throw new Error('Missing private Harness home');
  const data = join(resolve(home), 'mnemon');
  const profile = join(resolve(home), 'profiles/web');
  await mkdir(data, { recursive: true, mode: 0o700 });
  if ((await lstat(data)).isSymbolicLink()) throw new Error('Memory storage cannot be a symlink');
  await mkdir(profile, { recursive: true, mode: 0o700 });
  const path = join(profile, 'package.json');
  let manifest;
  try { manifest = JSON.parse(await readFile(path, 'utf8')); }
  catch (error) {
    if (error.code !== 'ENOENT') throw error;
    manifest = { name:'dsh-profile-web', private:true, dependencies:{}, dsh:{profile:{bundles:['@deepseek-ai/dsh-base','@deepseek-ai/dsh-web-app']}} };
  }
  if (!Array.isArray(manifest.dsh?.profile?.bundles)) throw new Error('Unsupported Harness profile');
  manifest.dependencies ??= {};
  const target = `file:${packageRoot}`;
  if (manifest.dependencies['dsh-mnemon'] && manifest.dependencies['dsh-mnemon'] !== target) throw new Error('Existing memory plugin conflict');
  const link = join(profile, 'node_modules/dsh-mnemon');
  await mkdir(join(profile, 'node_modules'), { recursive:true });
  try { await symlink(packageRoot, link, 'dir'); }
  catch (error) { if (error.code !== 'EEXIST' || await readlink(link) !== packageRoot) throw error; }
  manifest.dependencies['dsh-mnemon'] = target;
  if (!manifest.dsh.profile.bundles.includes('dsh-mnemon')) manifest.dsh.profile.bundles.push('dsh-mnemon');
  const temporary = `${path}.mnemon-${process.pid}.tmp`;
  await writeFile(temporary, JSON.stringify(manifest, null, 2) + '\n', { mode:0o600, flag:'wx' });
  await rename(temporary, path);
  process.env.MNEMON_DATA_DIR = data;
}
