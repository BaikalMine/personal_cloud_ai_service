const fs = require('node:fs');
const path = require('node:path');
const { test, expect } = require('@playwright/test');
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require('./helpers.cjs');
const { stage, frameAction } = require('./lora-workspace-helpers.cjs');

test('training intensity tracks preset and included images, and clears for an empty dataset', async ({ page }, info) => {
  test.setTimeout(120000);
  const origin = new URL(process.env.UI_PREVIEW_URL || 'http://127.0.0.1:18080').origin;
  await page.route('**/*', route => {
    const url = new URL(route.request().url());
    return url.origin === origin || ['blob:', 'data:'].includes(url.protocol) ? route.continue() : route.abort();
  });
  await installPreviewClock(page);
  await page.goto('/preview/lora-training');
  await settlePage(page);

  const hint = page.locator('[data-training-intensity]');
  await stage(page, 'training');
  await expect(hint).toBeHidden();
  await expect(hint).toHaveText('');

  await stage(page, 'material');
  const image = fs.readFileSync(path.join(__dirname, '../../docs/frontend/prototype/assets/portrait.jpg'));
  await page.locator('[data-lora-images]').setInputFiles(Array.from({ length: 60 }, (_, i) => ({
    name: `frame-${i + 1}.jpg`, mimeType: 'image/jpeg', buffer: image,
  })));
  const frames = page.locator('.lora-dataset-item');
  await expect(frames).toHaveCount(60);
  await expect(page.locator('[data-dataset-save-state]')).toHaveAttribute('data-state', 'saved', { timeout: 60000 });

  await stage(page, 'training');
  await page.locator('[name="preset"][value="balanced"]').check();
  await expect(hint).toBeVisible();
  await expect(hint).toHaveText('1600 шагов · примерно 26,7 показов на кадр; фактическое число зависит от группировки размеров.');
  await assertNoViewportOverflow(page, 'training intensity with 60 images');
  await page.screenshot({ path: info.outputPath('training-intensity-60.png'), fullPage: true });

  await page.locator('[name="preset"][value="quick"]').check();
  await expect(hint).toContainText('800 шагов · примерно 13,3 показов на кадр');
  await stage(page, 'captions');
  await (await frameAction(page, 0, 'include')).uncheck();
  await stage(page, 'training');
  await expect(hint).toContainText('800 шагов · примерно 13,6 показов на кадр');
  await page.locator('[name="preset"][value="balanced"]').check();
  await expect(hint).toContainText('1600 шагов · примерно 27,1 показов на кадр');
  await stage(page, 'captions');
  await (await frameAction(page, 0, 'include')).check();
  await stage(page, 'training');
  await expect(hint).toContainText('1600 шагов · примерно 26,7 показов на кадр');

  const epochMode = page.getByRole('radio', { name: 'Эпохи', exact: true });
  const epochInput = page.getByRole('spinbutton', { name: 'Количество эпох' });
  await epochMode.check();
  await expect(hint).toHaveText('Эпохи: 20 · Шаги: 1200 · 60 изображений');
  await stage(page, 'captions');
  await (await frameAction(page, 0, 'include')).uncheck();
  await stage(page, 'training');
  await expect(hint).toHaveText('Эпохи: 20 · Шаги: 1180 · 59 изображений');
  await epochInput.fill('10');
  await expect(hint).toHaveText('Эпохи: 10 · Шаги: 590 · 59 изображений');
  await epochInput.fill('100');
  await expect(hint).toContainText('от 2 до 84 эпох');
  await expect(page.locator('[data-lora-submit]')).toBeDisabled();
  await epochInput.fill('21');
  await expect(hint).toHaveText('Эпохи: 21 · Шаги: 1239 · 59 изображений');
  await expect(page.locator('[data-dataset-save-state]')).toHaveAttribute('data-state', 'saved');
  await assertNoViewportOverflow(page, 'training by epochs');
  await page.screenshot({ path: info.outputPath('training-epochs.png'), fullPage: true });
  await page.reload();
  await stage(page, 'training');
  await expect(epochMode).toBeChecked();
  await expect(epochInput).toHaveValue('21');
  await expect(hint).toContainText('Шаги: 1239');
  let reference = await frameAction(page, 1, 'reference');
  await reference.click();
  await expect(reference).toHaveAttribute('aria-pressed', 'true');
  await expect(await frameAction(page, 1, 'include')).toBeDisabled();
  await stage(page, 'material');
  await expect(page.locator('[data-lora-image-size]')).toContainText('Эталоны: 1');
  await expect(page.locator('[data-dataset-save-state]')).toHaveAttribute('data-state', 'saved');
  await page.reload();
  reference = await frameAction(page, 1, 'reference');
  await expect(reference).toHaveAttribute('aria-pressed', 'true');
  await stage(page, 'training');
  await expect(hint).toContainText('Шаги: 1218');
  await page.getByRole('radio', { name: 'Шаги', exact: true }).check();
  await expect(epochInput).toBeHidden();
  await expect(hint).toContainText('1600 шагов');
  await page.locator('[data-training-step-count]').fill('725');
  await expect(hint).toContainText('725 шагов');
  await expect(page.locator('[data-dataset-save-state]')).toHaveAttribute('data-state', 'saved');
  await page.reload();
  await stage(page, 'training');
  await expect(page.locator('[data-training-step-count]')).toHaveValue('725');
  await expect(hint).toContainText('725 шагов');

  await page.locator('[data-dataset-new]').click();
  await expect(frames).toHaveCount(0);
  await stage(page, 'training');
  await expect(hint).toBeHidden();
  await expect(hint).toHaveText('');
  await assertNoViewportOverflow(page, 'empty training dataset');
});
