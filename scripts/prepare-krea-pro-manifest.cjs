const fs = require('node:fs/promises');
const path = require('node:path');

(async () => {
  const root = path.resolve(__dirname, '..');
  const stage = path.join(root, 'artifacts/krea2-full-20261013');
  const assets = JSON.parse(await fs.readFile(path.join(stage, 'auxiliary-models.json')))
    .filter(item => !item.relative.startsWith('vosr2-source/'));
  const utilities = JSON.parse(await fs.readFile(path.join(stage, 'utility-models.json')));
  for (const item of utilities) assets.push({ ...item,
    relative: path.relative(path.join(stage, 'comfy-stage/models'), item.path).replaceAll('\\', '/') });
  for (const item of assets) {
    if (item.relative.includes('..') || path.isAbsolute(item.relative)) throw new Error('Invalid asset path');
    delete item.path; delete item.production_installed;
  }
  await fs.writeFile(path.join(root, 'integrations/comfy/krea2-full/assets.json'), JSON.stringify(assets, null, 2));
})().catch(error => { console.error(error); process.exitCode = 1; });
