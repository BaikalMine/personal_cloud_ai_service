import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const sourceRoot = process.argv[2];
const uiRoot = process.argv[3] || join(root, 'ui');
const plugins = [
  { name: 'dsh-context', reference: 'dsh-context-en.json', translations: ['ru-plugin-context.json', 'ru-plugin-context-extra.json'], version: '0.81.0', hash: '6549ee89e13973e7c391fdff4538b675e118361c123bbd89f586bbe053793701' },
  { name: 'skills-manager', package: '@michengai/dsh-skills-manager', reference: 'skills-manager-en.json', translations: ['ru-plugin-skills.json', 'ru-plugin-skills-extra.json'], version: '1.2.29', hash: 'dafbe435e4fd3daf78393f1b217385bb7abba74d13d3509ca4459cf6f2b34494' },
];
const placeholders = text => [...new Set(text.match(/\{[a-zA-Z_][a-zA-Z0-9_]*\}/g) || [])].sort().join(',');
for (const plugin of plugins) {
  const reference = JSON.parse(await readFile(join(root, 'locale-reference', plugin.reference), 'utf8'))[plugin.name];
  const translated = {};
  for (const file of plugin.translations) {
    const dictionary = JSON.parse(await readFile(join(uiRoot, file), 'utf8'))[plugin.name];
    for (const [key, value] of Object.entries(dictionary)) {
      if (key in translated || typeof value !== 'string') throw new Error(`Duplicate or invalid ${plugin.name}.${key}`);
      translated[key] = value;
    }
  }
  for (const [key, value] of Object.entries(reference)) {
    if (!(key in translated)) throw new Error(`Missing ${plugin.name}.${key}`);
    if (placeholders(value) !== placeholders(translated[key])) throw new Error(`Placeholder mismatch ${plugin.name}.${key}`);
  }
  for (const key of Object.keys(translated)) if (!(key in reference)) throw new Error(`Unknown ${plugin.name}.${key}`);
  if (sourceRoot) {
    const folder = join(sourceRoot, plugin.package || plugin.name);
    const manifest = JSON.parse(await readFile(join(folder, 'package.json'), 'utf8'));
    const hash = createHash('sha256').update(await readFile(join(folder, 'lib/client.js'))).digest('hex');
    if (manifest.version !== plugin.version || hash !== plugin.hash) throw new Error(`Review ${plugin.name} translations for this plugin build`);
  }
  console.log(`${plugin.name}: ${Object.keys(translated).length} translations verified`);
}
