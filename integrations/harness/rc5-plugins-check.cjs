const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  try {
    const page = await browser.newPage({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, locale: 'ru-RU', ignoreHTTPSErrors: true });
    const errors = []; page.on('pageerror', error => errors.push(error.message));
    await page.goto(process.env.HARNESS_UI_TEST_URL);
    await page.locator('body[data-gateway-harness]').waitFor();
    await page.waitForTimeout(2000);
    const welcome = page.getByRole('button', { name: /^(Продолжить|Continue)$/ });
    if (await welcome.isVisible()) await welcome.click();
    await page.getByRole('button', { name: 'Открыть меню', exact: true }).click();
    await page.getByRole('button', { name: 'Context Insights', exact: true }).click();
    await page.waitForTimeout(3000);
    const layout = await page.evaluate(() => ({ width: innerWidth, scroll: document.documentElement.scrollWidth }));
    assert(layout.scroll <= layout.width + 1, `Context panel causes horizontal overflow: ${JSON.stringify(layout)}`);
    console.log('CONTEXT TEXT', (await page.locator('body').innerText()).slice(0, 2500));
    console.log('BUTTONS', JSON.stringify(await page.locator('button').evaluateAll(nodes => nodes.map(n => ({ text: n.innerText, label: n.getAttribute('aria-label') })))));
    assert.deepEqual(errors, []);
    console.log('PASS: Context Insights opened without runtime errors');
    await page.getByRole('button', { name: 'Открыть меню', exact: true }).first().click();
    await page.getByRole('button', { name: 'More', exact: true }).click();
    await page.waitForTimeout(500);
    console.log('MORE TEXT', (await page.locator('body').innerText()).slice(0, 1000));
    console.log('MORE BUTTONS', JSON.stringify(await page.locator('button').evaluateAll(nodes => nodes.map(n => ({ text: n.innerText, label: n.getAttribute('aria-label') })))));
    await page.getByRole('button', { name: 'More', exact: true }).click();
    await page.getByRole('button', { name: 'Меню аккаунта', exact: true }).click();
    await page.getByText('Настройки', { exact: true }).click();
    await page.getByRole('dialog').waitFor();
    console.log('SETTINGS TABS', JSON.stringify(await page.getByRole('dialog').locator('button').allTextContents()));
    await page.getByRole('dialog').getByRole('button', { name: 'Skills', exact: true }).click();
    await page.waitForTimeout(2000);
    console.log('SKILLS TEXT', (await page.getByRole('dialog').innerText()).slice(0, 2500));
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exit(1); });
