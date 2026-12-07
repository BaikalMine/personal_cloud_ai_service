const { chromium, expect } = require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');
const fs = require('node:fs/promises');

(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  const page = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true, locale: 'ru-RU', ignoreHTTPSErrors: true });
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const composer = page.locator('[data-composer-input]');
  const metrics = async () => (await page.request.get('http://harness-fixture:3099/metrics')).json();
  async function send(text) {
    await composer.fill(text);
    await page.getByRole('button', { name: 'Отправить сообщение', exact: true }).click();
  }
  try {
    const initial = await metrics();
    await page.goto(process.env.HARNESS_UI_TEST_URL || 'http://gateway-fixture:3089/harness/');
    const welcome = page.getByRole('button', { name: /^(Продолжить|Continue)$/ });
    await page.locator('body[data-gateway-harness]').waitFor();
    await welcome.waitFor({ state: 'visible', timeout: 1500 }).catch(() => {});
    if (await welcome.isVisible()) await welcome.click();
    await page.locator('input[type=file]').setInputFiles({ name: 'compact-fixture.txt', mimeType: 'text/plain', buffer: Buffer.from('Neutral document review fixture.\n'.repeat(150)) });
    await expect(composer).toHaveAttribute('contenteditable', 'true', { timeout: 20000 });
    await send('Review the neutral sample document. ' + 'Its headings and dates are ordinary test data. '.repeat(40));
    await expect(page.getByRole('button', { name: 'Остановить ответ', exact: true })).toBeVisible({ timeout: 30000 });
    await composer.fill('/compact');
    await page.keyboard.press('Enter');
    const busyNotice = page.getByText('Сжатие не запущено: в чате шла работа или другое сжатие. Повторите команду после завершения ответа.', { exact: true });
    await expect(busyNotice).toBeVisible({ timeout: 10000 });
    await expect(busyNotice).toBeInViewport();
    await page.getByRole('button', { name: 'Скрыть сообщение о сжатии', exact: true }).click();
    await expect(busyNotice).not.toBeVisible();
    await expect(composer).toBeFocused();
    await composer.fill('/compact');
    await page.keyboard.press('Enter');
    await expect(busyNotice).toBeInViewport();
    await page.screenshot({ path: '/qa/compact-busy-running.png' });
    await expect(page.getByText('Neutral verification complete.', { exact: true })).toBeVisible({ timeout: 20000 });
    await expect(page.getByRole('button', { name: 'Отправить сообщение', exact: true })).toBeVisible({ timeout: 15000 });
    await expect(busyNotice).toBeVisible();
    await expect(busyNotice).toBeInViewport();
    await page.screenshot({ path: '/qa/compact-busy.png' });
    await fs.writeFile('/qa/compact-busy.html', await page.content());
    for (const width of [360, 390, 430, 1440]) {
      await page.setViewportSize({ width, height: width === 1440 ? 1000 : 844 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1)).toBe(false);
      await expect(busyNotice).toBeInViewport();
      const noticeBox = await page.locator('[data-gateway-compact-feedback]').boundingBox();
      const inputBox = await composer.boundingBox();
      expect(noticeBox.y).toBeGreaterThan(100);
      expect(noticeBox.y + noticeBox.height).toBeLessThanOrEqual(inputBox.y + 1);
      const dismiss = await page.getByRole('button', { name: 'Скрыть сообщение о сжатии', exact: true }).boundingBox();
      expect(dismiss.width).toBeGreaterThanOrEqual(44);
      expect(dismiss.height).toBeGreaterThanOrEqual(44);
    }
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole('button', { name: 'Открыть меню', exact: true }).click();
    await page.getByRole('button', { name: 'Настройки', exact: true }).click();
    const settings = page.getByRole('dialog');
    await settings.getByRole('button', { name: 'Тёмное', exact: true }).click();
    await settings.getByRole('button', { name: 'Закрыть', exact: true }).click();
    if (await page.getByRole('button', { name: 'Закрыть меню', exact: true }).isVisible()) await page.getByRole('button', { name: 'Закрыть меню', exact: true }).click();
    await expect(page.locator('body')).toHaveAttribute('data-ds-dark-theme');
    await expect(busyNotice).toBeInViewport();
    await page.screenshot({ path: '/qa/compact-busy-dark.png' });
    const before = await metrics();
    expect(before.chat_calls).toBe(initial.chat_calls + 1);
    expect(before.compact_calls).toBe(initial.compact_calls);
    await send('/compact');
    await expect.poll(async () => (await metrics()).compact_calls, { timeout: 30000 }).toBe(initial.compact_calls + 1);
    await expect.poll(async () => (await metrics()).active_leases, { timeout: 15000 }).toBe(0);
    await expect(page.locator('[data-gateway-compact-feedback]')).not.toBeVisible();
    await page.screenshot({ path: '/qa/compact-idle.png' });
    await fs.writeFile('/qa/compact-idle.html', await page.content());
    const after = await metrics();
    expect(after.model_without_lease).toBe(0);
    expect(after.chat_calls).toBe(initial.chat_calls + 1);
    expect(errors).toEqual([]);
    await page.reload();
    await expect(page.getByText(/Контекст сокращён|Сокращено записей истории|Compacted/).first()).toBeVisible({ timeout: 15000 });
    await fs.writeFile('/qa/compact-report.json', JSON.stringify({ ok: true, before, after, errors }, null, 2));
    console.log('Manual compact verified on neutral history: busy refusal, idle summary, task lease, release and persistence.');
  } catch (error) {
    await page.screenshot({ path: '/qa/compact-failure.png' }).catch(() => {});
    await fs.writeFile('/qa/compact-failure.json', JSON.stringify({ error: String(error), errors, metrics: await metrics().catch(() => null) }, null, 2));
    throw error;
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
