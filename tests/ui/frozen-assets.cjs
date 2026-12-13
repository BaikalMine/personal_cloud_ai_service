const fs = require('node:fs');
const path = require('node:path');

exports.installFrozenAssets = async page => {
  const root = process.env.UI_FROZEN_ASSET_ROOT;
  if (!root) return;
  const names = new Set(['generate.js', 'generation-results.js', 'studio.css']);
  await page.route('**/static/**', async route => {
    const name = new URL(route.request().url()).pathname.slice('/static/'.length);
    if (!names.has(name)) return route.continue();
    await route.fulfill({status: 200, contentType: name.endsWith('.css') ? 'text/css' : 'application/javascript',
      body: fs.readFileSync(path.join(root, name))});
  });
};
