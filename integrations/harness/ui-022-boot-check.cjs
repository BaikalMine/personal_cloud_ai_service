const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const fs = require('node:fs');

(async () => {
  const browser = await chromium.launch({ headless:true, args:['--no-sandbox'] });
  const page = await browser.newPage({ locale:'ru-RU' });
  page.on('pageerror', error => console.error('PAGEERROR', error.stack || error.message));
  page.on('console', message => { if (message.type() === 'error' || message.type() === 'warning') console.error('CONSOLE', message.type(), message.text()); });
  page.on('requestfailed', request => console.error('REQUESTFAILED', request.method(), new URL(request.url()).pathname, request.failure()?.errorText));
  page.on('response', response => { if (response.url().includes('harness-ui')) console.log('PLUGIN', response.status(), response.url()); });
  await page.route('**/harness/plugins/**', async route => {
    if (!route.request().url().includes('@ai-gateway/harness-ui/client.js')) return route.continue();
    const response = await route.fetch();
    let body = await response.text();
    if (process.env.QA_CLIENT_PATH) {
      const id = body.indexOf("id: '@ai-gateway/harness-ui'");
      const start = body.lastIndexOf('window.__ModuleLoader__.load({', id);
      const next = body.indexOf('window.__ModuleLoader__.load({', id);
      if (id < 0 || start < 0 || next < 0) throw new Error('QA client replacement anchors missing');
      body = body.slice(0, start) + fs.readFileSync(process.env.QA_CLIENT_PATH, 'utf8') + '\n' + body.slice(next);
    }
    if (process.env.QA_TEST_LOCALE_FIX === '1') {
      const old = "ctx.effect(() => ctx.locale.addLanguage({ id: 'ru', label: 'Русский', fallback: 'en' }), 'gateway: Russian language');";
      const updated = "ctx.effect(() => { if (!ctx.locale.getSnapshot().locales.some(language => language.id === 'ru')) return ctx.locale.addLanguage({ id: 'ru', label: 'Русский', fallback: 'en' }); }, 'gateway: Russian language');";
      if (body.split(old).length !== 2) throw new Error('QA locale patch anchor missing');
      body = body.replace(old, updated);
      const loop = "for (const [namespace, dictionary] of Object.entries(dictionaries)) {";
      if (body.split(loop).length !== 2) throw new Error('QA dictionaries anchor missing');
      body = body.replace(loop, `${loop}\n        if (!namespace.startsWith('gateway') && !['mnemon','dsh-context','skills-manager'].includes(namespace)) continue;`);
    }
    const start = body.indexOf("id: '@ai-gateway/harness-ui'");
    const apply = body.indexOf('function apply(ctx) {', start);
    const end = body.indexOf("    return { inject: ['locale'", apply);
    if (start < 0 || apply < 0 || end < 0) throw new Error('QA instrumentation anchors missing');
    const segment = body.slice(apply, end).replace('function apply(ctx) {', "function apply(ctx) { try {");
    const close = segment.lastIndexOf('    }');
    const instrumented = segment.slice(0, close) + "    } catch(e) { console.error('GATEWAY_APPLY_ERROR', e && e.stack || e); throw e; }\n" + segment.slice(close);
    await route.fulfill({ response, body:body.slice(0, apply) + instrumented + body.slice(end) });
  });
  try {
    await page.goto('http://gateway-fixture:3089/harness/', { waitUntil:'domcontentloaded', timeout:30000 });
    await page.waitForTimeout(8000);
    const text = await page.locator('body').innerText();
    console.log('BODY', text.slice(0, 4000));
    if ((process.env.QA_TEST_LOCALE_FIX === '1' || process.env.QA_CLIENT_PATH) && text.includes('Failed to load plugins')) throw new Error('Plugin activation still failed');
    if (process.env.QA_CLIENT_PATH) {
      const welcome = page.getByRole('button', {name:/^(Продолжить|Continue)$/});
      if (await welcome.isVisible()) await welcome.click();
      await page.locator('[data-composer-input][contenteditable="true"]').waitFor({ timeout:20000 });
      console.log('PASS: QA client booted and composer is available');
    }
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
