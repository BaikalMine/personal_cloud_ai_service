const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  try {
    for (const width of [320, 360, 390, 430, 1440]) {
      const page = await browser.newPage({ viewport: { width, height: 900 }, isMobile: width < 500, hasTouch: width < 500, locale: 'ru-RU', colorScheme: 'dark' });
      const errors = [];
      page.on('pageerror', error => errors.push(error.message));
      await page.goto('http://preview:18080/preview/gallery', { waitUntil: 'networkidle' });
      const cards = page.locator('.media-library-card');
      assert.ok(await cards.count() >= 2);
      if (width <= 430) {
        const first = await cards.nth(0).boundingBox();
        const second = await cards.nth(1).boundingBox();
        assert.ok(Math.abs(first.y - second.y) < 2, `${width}: expected two columns`);
        for (const control of await cards.nth(0).locator('.gallery-card-actions > .button, .gallery-card-actions > button, .gallery-card-actions summary').all()) {
          const rect = await control.boundingBox();
          assert.ok(rect.width >= 44 && rect.height >= 44, `${width}: touch target is too small`);
          assert.ok(rect.x >= 0 && rect.x + rect.width <= width, `${width}: control outside viewport`);
        }
        for (const index of [0, 1]) {
          const menu = cards.nth(index).locator('.gallery-card-menu');
          await menu.locator('summary').click();
          const rect = await menu.locator('.gallery-card-menu-actions').boundingBox();
          assert.ok(rect.x >= 0 && rect.x + rect.width <= width, `${width}: menu outside viewport`);
          await menu.locator('summary').click();
        }
        const checkbox = cards.nth(0).locator('[data-gallery-select]');
        await cards.nth(0).locator('.media-library-select').click({ position: { x: 3, y: 3 } });
        assert.equal(await checkbox.isChecked(), true, `${width}: selection touch target`);
        await checkbox.uncheck();
      }
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${width}: horizontal overflow`);
      assert.deepEqual(errors, []);
      await page.screenshot({ path: `/out/gallery-${width}.png` });
      console.log(`${width}: gallery layout and actions passed`);
      await page.close();
    }
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exit(1); });
