const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, locale: 'ru-RU', ignoreHTTPSErrors: true });
  const page = await context.newPage();
  page.on('pageerror', e => console.log('PAGEERROR', e.message));
  await page.goto(process.env.HARNESS_UI_TEST_URL);
  await page.locator('body[data-gateway-harness]').waitFor();
  await page.waitForTimeout(2000);
  const notice = page.getByRole('button', { name: 'Продолжить', exact: true });
  if (await notice.isVisible()) await notice.click();
  const menu = page.getByRole('button', { name: 'Открыть меню', exact: true });
  if (await menu.isVisible()) await menu.click();
  await page.waitForTimeout(1000);
  const more = page.getByRole('button', {name: 'More', exact: true});
  if (await more.isVisible()) { await more.click(); await more.click(); }
  const account = page.getByRole('button', {name: 'Меню аккаунта'});
  if (await account.isVisible()) await account.click();
  await page.waitForTimeout(500);
  console.log('BUTTONS', JSON.stringify(await page.getByRole('button').allTextContents()));
  console.log('ATTRS', JSON.stringify(await page.locator('button').evaluateAll(nodes => nodes.map(n => ({text:n.innerText, aria:n.getAttribute('aria-label'), title:n.getAttribute('title')})))));
  console.log('BODY', (await page.locator('body').innerText()).slice(0, 3500));
  await browser.close();
})().catch(e => { console.error(e); process.exit(1); });
