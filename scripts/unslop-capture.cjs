const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const fs = require('node:fs/promises');
const paths = ['app', 'generate', 'gallery', 'lora-library', 'lora-training', 'admin', 'users', 'storage'];
(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  const report = [];
  try {
    for (const viewport of [{ name: 'mobile', width: 390, height: 844 }, { name: 'desktop', width: 1440, height: 1000 }]) {
      const context = await browser.newContext({ viewport, locale: 'ru-RU', colorScheme: 'dark', isMobile: viewport.name === 'mobile', hasTouch: viewport.name === 'mobile' });
      for (const path of paths) {
        const page = await context.newPage();
        const errors = []; page.on('pageerror', error => errors.push(error.message));
        const response = await page.goto(`http://preview:18080/preview/${path}`, { waitUntil: 'networkidle' });
        await page.screenshot({ path: `/out/${path}-${viewport.name}.png` });
        const metrics = await page.evaluate(() => ({ width: innerWidth, scroll: document.documentElement.scrollWidth, title: document.title }));
        report.push({ path, viewport: viewport.name, status: response.status(), ...metrics, errors });
        await page.close();
      }
      await context.close();
    }
    await fs.writeFile('/out/report.json', JSON.stringify(report, null, 2));
    console.log(JSON.stringify(report));
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exit(1); });
