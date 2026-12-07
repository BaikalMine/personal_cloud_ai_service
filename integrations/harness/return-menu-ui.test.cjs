const { chromium } = require('playwright');
const assert = require('node:assert/strict');

(async () => {
  const browser = await chromium.launch({ headless:true, args:['--no-sandbox'] });
  try {
    for (const width of [1440, 390]) {
      const mobile = width === 390;
      const page = await browser.newPage({viewport:{width,height:900},isMobile:mobile,hasTouch:mobile,locale:'ru-RU'});
      const errors = [];
      page.on('pageerror', error => errors.push(error.message));
      page.on('console', message => {
        if (message.type()==='error' && !message.text().startsWith('Failed to load resource:')) errors.push(message.text());
      });
      for (let attempt=0; attempt<20; attempt++) {
        const response = await page.goto('http://gateway-fixture:3089/harness/', {waitUntil:'domcontentloaded'});
        if (response.status() !== 503) break;
        errors.length = 0;
        await new Promise(resolve=>setTimeout(resolve,500));
      }
      try {
        await page.locator('body[data-gateway-harness]').waitFor({state:'attached',timeout:20000});
      } catch (error) {
        console.error('Fixture startup:', errors, (await page.locator('body').innerText()).slice(0,500));
        throw error;
      }
      const welcome = page.getByRole('button',{name:/^(Продолжить|Continue)$/});
      if (await welcome.isVisible()) await welcome.click();
      if (mobile) await page.locator('button.gateway-harness-menu').click();
      const trigger = page.locator('button[data-gateway-return-menu]');
      await trigger.waitFor({state:'visible'});
      assert.equal(await page.locator('.ai-gateway-return-bar').isVisible(), mobile);
      await trigger.click();
      const back = page.getByRole('menuitem',{name:'Вернуться в AI Gateway'});
      await back.waitFor({state:'visible'});
      await page.getByRole('menuitem',{name:'Настройки'}).waitFor({state:'visible'});
      await page.screenshot({path:'/qa/return-menu-'+width+'.png'});
      await page.route('**/app', route=>route.fulfill({body:'Gateway fixture'}));
      await Promise.all([page.waitForURL('**/app'),back.click()]);
      assert.deepEqual(errors, []);
      await page.close();
      console.log('PASS native return menu, preserved settings and navigation at '+width+'px');
    }
  } finally { await browser.close(); }
})().catch(error=>{ console.error(error); process.exitCode=1; });
