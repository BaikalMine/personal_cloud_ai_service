const { test, expect } = require('@playwright/test');
const path = require('node:path');
const script = path.join(__dirname, '../../internal/gateway/static/lora-auto-verification.js');
const css = path.join(__dirname, '../../internal/gateway/static/lora-auto-verification.css');

async function setup(page, handler) {
  await page.route('http://localhost/api/lora-training/usage/*', handler);
  await page.route('http://localhost/', route => route.fulfill({ contentType: 'text/html', body: '<!doctype html>' }));
  await page.goto('http://localhost/');
  await page.setContent('<main data-lora-training-page><section data-auto-verification hidden><header><h3>Совместимость с моделями</h3><p data-auto-status role="status"></p><button data-auto-refresh>Обновить</button></header><div data-auto-content></div></section></main>');
  await page.addStyleTag({ path: css });
  await page.addScriptTag({ path: script });
  await page.evaluate(() => document.querySelector('main').dispatchEvent(new CustomEvent('lora-training-state', { detail: { id: 'synthetic-job', state: 'completed' } })));
}

test('renders model compatibility and reasons', async ({ page }) => {
  await setup(page, route => route.fulfill({ json: { job_id: 'synthetic-job', state: 'ready', message: 'Архитектура моделей проверена.', models: [
    { id: 'a', name: 'Модель A', available: true }, { id: 'b', name: 'Модель B', available: false, reason: 'Архитектура не соответствует.' }
  ] } }));
  const panel = page.locator('[data-auto-verification]');
  await expect(panel).toBeVisible();
  await expect(panel).toContainText('Совместима');
  await expect(panel).toContainText('Архитектура не соответствует.');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
});

test('reports failures and can retry without inventing results', async ({ page }) => {
  let calls = 0;
  await setup(page, route => { calls++; return calls === 1 ? route.fulfill({ status: 503, json: { error: 'Проверка недоступна.' } }) : route.fulfill({ json: { job_id: 'synthetic-job', state: 'no_models', message: 'Нет доступных моделей.', models: [] } }); });
  await expect(page.locator('[data-auto-status]')).toContainText('Проверка недоступна');
  await page.locator('[data-auto-refresh]').click();
  await expect(page.locator('[data-auto-status]')).toContainText('Нет доступных моделей');
  await expect(page.locator('.lora-auto-candidate')).toHaveCount(0);
});
