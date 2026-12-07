const { chromium } = require('@playwright/test');
const fs = require('node:fs/promises');
const path = require('node:path');

(async () => {
  const base = 'http://127.0.0.1:8188';
  const doc = JSON.parse(await fs.readFile(path.join(__dirname, '../artifacts/krea2-v29-20261110/full-text.workflow.json'), 'utf8'));
  const browser = await chromium.launch({ headless: true });
  try {
    const page = await browser.newPage();
    let submissions = 0;
    await page.route('**/*', route => {
      const request = route.request(), url = new URL(request.url());
      if (url.pathname.endsWith('/prompt') && request.method() === 'POST') submissions++;
      if (url.origin !== base || !['GET', 'HEAD'].includes(request.method()) ||
          /^\/(?:api\/)?(?:history|queue|userdata)(?:\/|\?|$)/.test(url.pathname)) return route.abort();
      return route.continue();
    });
    await page.goto(base, { waitUntil: 'domcontentloaded', timeout: 60000 });
    await page.waitForFunction(() => window.comfyAPI?.app?.app?.graph && window.LiteGraph?.registered_node_types?.LCPipeEdit, { timeout: 60000 });
    const result = await page.evaluate(async source => {
      const app = window.comfyAPI.app.app;
      await app.loadGraphData(source);
      const hub = app.graph.getNodeById(3540), panel = app.graph.getNodeById(3496);
      const set = enabled => {
        for (const node of [hub, panel]) {
          if (node.widgets?.[0]) node.widgets[0].value = enabled;
          if (node.widgets?.[1]) node.widgets[1].value = false;
        }
        for (const id of [3537, 3538, 3539]) app.graph.getNodeById(id).mode = enabled && id === 3537 ? 0 : 4;
      };
      set(false);
      let rejected = false;
      try { await app.graphToPrompt(); }
      catch (error) { rejected = String(error.message).includes('выключены все энкодеры'); }
      set(true);
      const good = await app.graphToPrompt();
      const switchInputs = good.output['3541'].inputs;
      return {
        all_disabled_rejected: rejected,
        active_text_exported: Object.values(switchInputs).some(value => Array.isArray(value) && String(value[0]) === '3537'),
        restriction: hub.properties.toggleRestriction,
      };
    }, doc);
    if (!result.all_disabled_rejected || !result.active_text_exported || result.restriction !== 'always one' || submissions !== 0) {
      throw new Error(JSON.stringify({ ...result, submissions }));
    }
    console.log(JSON.stringify({ ...result, submissions }));
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
