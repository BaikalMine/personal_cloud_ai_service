const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');

(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, locale: 'ru-RU', ignoreHTTPSErrors: true });
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const report = [];
  const shot = name => page.screenshot({ path: `/qa/${name}.png` });
  async function dismissWelcome() {
    const notice = page.getByRole('button', { name: /^(Продолжить|Continue)$/ });
    if (await notice.isVisible()) {
      await notice.click();
      await notice.waitFor({ state: 'hidden' });
    }
  }
  async function geometry(name) {
    const result = await page.evaluate(() => {
      const input = document.querySelector('[data-composer-card]');
      const frame = document.querySelector('.pI_x6G_frame');
      return { width: innerWidth, height: visualViewport.height, scroll: document.documentElement.scrollWidth,
        composer: input?.getBoundingClientRect().toJSON(), frame: frame.getBoundingClientRect().toJSON(),
        fontSize: getComputedStyle(document.querySelector('[data-composer-input]')).fontSize };
    });
    assert.ok(result.scroll <= result.width + 1, `${name}: horizontal overflow`);
    assert.ok(result.composer.x >= 0 && result.composer.right <= result.width + 1, `${name}: composer clipped`);
    assert.ok(result.composer.bottom <= result.height + 1, `${name}: composer below viewport`);
    assert.ok(parseFloat(result.fontSize) >= 16, `${name}: mobile input autozoom risk`);
    report.push({ name, ...result });
  }
  async function openSettings() {
    await page.getByRole('button', { name: 'Открыть меню', exact: true }).click();
    await page.getByRole('button', { name: 'Меню аккаунта', exact: true }).click();
    await page.getByText('Настройки', { exact: true }).click();
    await page.getByRole('dialog').waitFor();
  }
  await page.goto(process.env.HARNESS_UI_TEST_URL || 'http://gateway-fixture:3089/harness/');
  await page.locator('body[data-gateway-harness]').waitFor();
  await page.waitForTimeout(1500);
  await dismissWelcome();
  assert.equal(await page.locator('html').getAttribute('lang'), 'ru');
  for (const size of [{ width: 360, height: 800 }, { width: 390, height: 844 }, { width: 430, height: 932 }]) {
    await page.setViewportSize(size);
    await page.waitForTimeout(350);
    await geometry(`empty-${size.width}`);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await shot('mobile-chat-ru');
  await page.getByRole('button', { name: 'Открыть меню', exact: true }).click();
  await page.waitForTimeout(350);
  assert.equal(await page.locator('.gateway-harness-menu').getAttribute('aria-expanded'), 'true');
  assert.equal(await page.locator('.pI_x6G_centerCol').evaluate(element => element.inert), true);
  await shot('mobile-menu-ru');
  await page.locator('.gateway-harness-backdrop').click({ position: { x: 30, y: 600 } });
  await page.waitForTimeout(300);
  assert.equal(await page.locator('.gateway-harness-menu').getAttribute('aria-expanded'), 'false');
  await openSettings();
  const dialog = page.getByRole('dialog');
  const rect = await dialog.boundingBox();
  assert.ok(rect.x === 0 && rect.width === 390, 'Settings must use full mobile width');
  await shot('mobile-settings-ru');
  await dialog.getByRole('button', { name: 'Модели', exact: true }).click();
  if (process.env.HARNESS_UI_TEST_URL) {
    await dialog.getByText('Local Ollama', { exact: true }).waitFor({ timeout: 15000 });
    assert.equal(await dialog.getByText(/settings are unavailable|Не удалось загрузить каталог/).count(), 0);
  }
  await page.waitForTimeout(300);
  await shot('mobile-models-ru');
  await dialog.getByRole('button', { name: 'Основные', exact: true }).click();
  await dialog.getByRole('button', { name: 'Русский', exact: true }).click();
  await page.getByRole('menuitem', { name: 'English', exact: true }).click();
  await page.reload();
  await page.locator('body[data-gateway-harness]').waitFor();
  await page.waitForTimeout(1200);
  await dismissWelcome();
  assert.equal(await page.locator('html').getAttribute('lang'), 'en', 'Explicit language must persist');
  await page.getByRole('button', { name: 'Open menu', exact: true }).click();
  await page.getByRole('button', { name: 'Account menu', exact: true }).click();
  await page.getByText('Settings', { exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'English', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Русский', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Тёмное', exact: true }).click();
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.locator('body[data-ds-dark-theme]').waitFor();
  await page.waitForTimeout(350);
  await shot('mobile-settings-dark-ru');
  await page.getByRole('dialog').getByRole('button', { name: 'Закрыть', exact: true }).click();
  const closeMenu = page.locator('.gateway-harness-menu[aria-expanded=true]');
  if (await closeMenu.isVisible()) await closeMenu.click();
  await page.locator('input[type=file]').setInputFiles({ name: 'verification-note.txt', mimeType: 'text/plain', buffer: Buffer.from('Synthetic mobile attachment verification.') });
  await page.getByRole('button', { name: 'Удалить файл verification-note.txt', exact: true }).waitFor();
  await page.locator('[data-composer-input]').fill('Read the attached verification-note.txt and confirm receipt.');
  await shot('mobile-attachment-ru');
  await page.getByRole('button', { name: 'Отправить сообщение', exact: true }).click();
  await page.getByText('Harness file verification complete.', { exact: true }).waitFor({ timeout: 45000 });
  await geometry('chat-after-response');
  await page.reload();
  await page.locator('body[data-ds-dark-theme]').waitFor();
  await page.getByText('Harness file verification complete.', { exact: true }).waitFor({ timeout: 15000 });
  await dismissWelcome();
  await page.locator('[data-composer-input]').fill('cancel-fixture');
  await page.getByRole('button', { name: 'Отправить сообщение', exact: true }).click();
  await page.getByRole('button', { name: 'Остановить ответ', exact: true }).waitFor();
  await page.waitForTimeout(1000);
  await shot('mobile-stream-ru');
  await page.getByRole('button', { name: 'Остановить ответ', exact: true }).click();
  await page.getByRole('button', { name: 'Отправить сообщение', exact: true }).waitFor();
  await page.setViewportSize({ width: 390, height: 450 });
  await page.locator('[data-composer-input]').focus();
  await page.waitForTimeout(400);
  await geometry('keyboard-height-450');
  await shot('mobile-keyboard-height-ru');
  await page.setViewportSize({ width: 390, height: 844 });
  await shot('mobile-chat-dark-ru');
  await page.getByRole('button', { name: 'Открыть правую панель', exact: true }).click();
  await page.waitForTimeout(450);
  const panel = page.locator('[data-sidebar-right-open]');
  await panel.waitFor({ state: 'visible' });
  const panelBox = await panel.boundingBox();
  assert.ok(panelBox.x >= -1 && panelBox.width <= 391, 'Right drawer must fit screen');
  await shot('mobile-files-panel-ru');
  for (const width of [320, 360, 390, 430]) {
    await page.setViewportSize({ width, height: 844 });
    await page.getByRole('button', { name: 'Открыть меню', exact: true }).click();
    await page.waitForTimeout(350);
    assert.equal(await page.locator('.gateway-harness-menu').getAttribute('aria-expanded'), 'true');
    assert.equal(await panel.isVisible(), false, `${width}: right drawer must not cover navigation`);
    assert.ok(await page.locator('.pI_x6G_sidebarCol').isVisible(), `${width}: navigation must remain visible`);
    if (width === 390) await shot('mobile-files-menu-ru');
    await page.getByRole('button', { name: 'Закрыть меню', exact: true }).click();
    await page.waitForTimeout(350);
    assert.ok(await panel.isVisible(), `${width}: right drawer must return after navigation closes`);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: 'Свернуть правую панель', exact: true }).click();
  await page.setViewportSize({ width: 844, height: 390 });
  await page.waitForTimeout(400);
  await shot('mobile-landscape-ru');
  assert.ok(await page.locator('[data-composer-card]').isVisible(), 'Landscape composer missing');
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.waitForTimeout(400);
  await shot('desktop-chat-ru');
  await page.getByRole('button', { name: 'Меню аккаунта', exact: true }).click();
  await page.getByText('Настройки', { exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Режимы агента', exact: true }).waitFor();
  await shot('desktop-settings-ru');
  const metrics = await (await page.request.get('http://harness-fixture:3099/metrics')).json();
  assert.ok(metrics.fileSeen && metrics.cancelled, 'Synthetic file and cancellation checks failed');
  assert.deepEqual(errors, [], 'Browser runtime errors');
  await fs.writeFile('/qa/mobile-report.json', JSON.stringify({ report, metrics, errors }, null, 2));
  console.log('RUSSIAN MOBILE UI PASSED: language persistence, settings, models, file send, stream, cancel, history, keyboard-height, drawers, desktop');
  await browser.close();
})().catch(error => { console.error(error); process.exit(1); });
