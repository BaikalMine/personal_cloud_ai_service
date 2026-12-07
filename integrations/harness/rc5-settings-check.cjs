const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');

(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true,
    hasTouch: true, locale: 'ru-RU', ignoreHTTPSErrors: true, colorScheme: 'light' });
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  const managed = process.env.HARNESS_EXPECT_MANAGED !== '0';
  await page.goto(process.env.HARNESS_UI_TEST_URL);
  await page.locator('body[data-gateway-harness]').waitFor();
  await page.waitForTimeout(1500);
  const notice = page.getByRole('button', { name: 'Продолжить', exact: true });
  if (await notice.isVisible()) { await notice.click(); await notice.waitFor({ state: 'hidden' }); }
  await page.getByRole('button', { name: 'Открыть меню', exact: true }).click();
  await page.getByRole('button', { name: 'Меню аккаунта', exact: true }).click();
  await page.getByText('Настройки', { exact: true }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: 'Модели', exact: true }).click();
  if (!managed) {
    await dialog.getByText(/settings are unavailable in this browser/).waitFor();
    await page.screenshot({ path: '/qa/settings-error-reproduced.png' });
    console.log('Original HTTPS settings failure reproduced.');
  } else {
    await dialog.getByText('Local Ollama', { exact: true }).waitFor({ timeout: 20000 });
    assert.equal(await dialog.getByText(/settings are unavailable|Не удалось загрузить каталог/).count(), 0);
    await page.screenshot({ path: '/qa/settings-models-fixed.png' });
    await page.getByRole('button', { name: 'Изменить Local Ollama (ollama-local)', exact: true }).click();
    await page.getByRole('button', { name: 'Отмена', exact: true }).waitFor();
    assert.ok((await page.locator('input').evaluateAll(inputs => inputs.map(input => input.value)))
      .includes('fixture-model'), 'Configured model must be present in the provider editor');
    await page.screenshot({ path: '/qa/settings-model-editor-fixed.png' });
    await page.getByRole('button', { name: 'Отмена', exact: true }).click();
    await dialog.getByRole('button', { name: 'Основные', exact: true }).click();
    await dialog.getByRole('button', { name: 'Тёмное', exact: true }).click();
    await page.locator('body[data-ds-dark-theme]').waitFor();
    await page.waitForTimeout(500);
    await page.reload();
    await page.locator('body[data-ds-dark-theme]').waitFor();
    assert.equal(await notice.isVisible(), false, 'Welcome acknowledgement must persist on the managed Host');
    const second = await context.newPage();
    await second.goto(process.env.HARNESS_UI_TEST_URL);
    await second.locator('body[data-ds-dark-theme]').waitFor();
    assert.equal(await second.locator('html').getAttribute('lang'), 'ru');
    await second.close();
    assert.deepEqual(errors, []);
    console.log('HTTPS SETTINGS PASSED: provider catalog, durable theme, acknowledgement, second page, no browser errors.');
  }
  await browser.close();
})().catch(e => { console.error(e); process.exit(1); });
