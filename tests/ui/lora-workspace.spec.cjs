const { test, expect } = require('@playwright/test');
const AxeBuilder = require('@axe-core/playwright').default;
const fs = require('node:fs');
const path = require('node:path');
const { settlePage, assertNoViewportOverflow } = require('./helpers.cjs');
const { installCaptionFixture } = require('./caption-fixture.cjs');

const stage = (page, value) => page.locator(`[data-training-step="${value}"]`).click();
const inline = page => page.locator('[data-caption-inline]');
const field = page => inline(page).locator('[data-caption-text]');
const saved = page => expect(page.locator('[data-dataset-save-state]')).toHaveAttribute('data-state', 'saved');
const prepare = async (page, count = 5) => {
  await page.goto('/preview/lora-training?new=1'); await settlePage(page);
  await page.locator('[name="name"]').fill('Portrait workspace');
  await page.locator('[name="trigger_word"]').fill('person_x');
  await page.locator('[data-lora-images]').setInputFiles(Array.from({ length: count }, (_, i) => ({
    name: `frame-${i + 1}.jpg`, mimeType: 'image/jpeg',
    buffer: fs.readFileSync(path.join(__dirname, '../../docs/frontend/prototype/assets', i % 2 ? 'portrait-2.jpg' : 'portrait.jpg')),
  })));
  await expect(page.locator('.lora-dataset-item')).toHaveCount(count); await saved(page);
  await stage(page, 'captions');
};

test.beforeEach(async ({ page }) => { page.on('pageerror', error => { throw error; }); });

test('four stages preserve edits and do not launch on navigation or reload', async ({ page }, info) => {
  let launches = 0;
  page.on('request', request => { if (request.method() === 'POST' && request.url().endsWith('/train')) launches++; });
  await prepare(page, 2);
  await expect(inline(page)).toBeVisible();
  await expect(inline(page).locator('[data-caption-trigger]')).toHaveText('person_x');
  await field(page).fill('Blue jacket, window light.');
  await inline(page).locator('[data-caption-next]').click();
  await field(page).fill('Side view, green coat.'); await saved(page);
  await stage(page, 'training');
  await page.getByText('Параметры пресета', { exact: true }).click();
  await expect(page.locator('[data-training-preset="balanced"]')).toContainText('1600');
  await stage(page, 'result');
  await expect(page.locator('[data-lora-job]')).toHaveCount(0);
  await stage(page, 'captions');
  await expect(field(page)).toHaveValue('Side view, green coat.');
  await page.reload(); await settlePage(page);
  await expect(page.locator('[data-lora-training-page]')).toHaveAttribute('data-training-stage', 'captions');
  await expect(field(page)).toHaveValue('Blue jacket, window light.');
  expect(launches).toBe(0);
  await inline(page).locator('[data-caption-image]').evaluate(img => img.decode());
  for (const theme of ['light', 'dark']) {
    await page.evaluate(value => { document.documentElement.style.setProperty('--transition-fast', '0s'); localStorage.setItem('ai_gateway_theme', value); window.dispatchEvent(new StorageEvent('storage', { key: 'ai_gateway_theme', newValue: value, storageArea: localStorage })); }, theme);
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await assertNoViewportOverflow(page, 'caption workspace');
    await page.screenshot({ path: info.outputPath(`workspace-${theme}.png`), fullPage: true });
  }
  const result = await new AxeBuilder({ page }).include('[data-lora-training-page]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
  expect(result.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
});

test('hidden identity validation reveals material before launch', async ({ page }) => {
  await prepare(page);
  await stage(page, 'material');
  await page.locator('[name="name"]').fill('x'); await saved(page);
  await stage(page, 'training');
  await page.locator('[data-lora-submit]').click();
  await expect(page.locator('[name="name"]')).toBeFocused();
  await expect(page.locator('[data-lora-training-page]')).toHaveAttribute('data-training-stage', 'material');
  await expect(page.locator('[data-lora-job]')).toHaveCount(0);
});

test('launch selects exactly one run and reload never resubmits it', async ({ page }) => {
  await prepare(page);
  await page.getByText('Общее описание для пустых подписей', { exact: true }).click();
  await page.locator('[name="global_caption"]').fill('Studio portrait, daylight.'); await saved(page);
  let launches = 0;
  page.on('request', request => { if (request.method() === 'POST' && request.url().endsWith('/train')) launches++; });
  await stage(page, 'material'); await page.locator('[name="name"]').press('Enter');
  expect(launches).toBe(0);
  await stage(page, 'training'); await page.locator('[data-lora-submit]').click();
  await expect(page.locator('[data-lora-job]')).toHaveCount(1);
  await expect(page.locator('[data-lora-training-page]')).toHaveAttribute('data-training-stage', 'result');
  const run = await page.locator('[data-lora-job]').getAttribute('data-job-id');
  await expect(page).toHaveURL(new RegExp(`run=${run}`));
  await page.reload(); await settlePage(page);
  await expect(page.locator('[data-lora-job]')).toHaveCount(1);
  await expect(page.locator('[data-lora-job]')).toHaveAttribute('data-job-id', run);
  expect(launches).toBe(1);
  await expect(page.getByRole('link', { name: 'Исходная версия набора' })).toHaveAttribute('href', /\/train-lora\?version=/);
  await stage(page, 'material');
  await page.locator('[data-dataset-new]').click();
  await expect(page.locator('[data-lora-job]')).toHaveCount(0);
  expect(new URL(page.url()).searchParams.has('run')).toBe(false);
  await page.reload(); await settlePage(page);
  await expect(page.locator('.lora-dataset-item')).toHaveCount(0);
  expect(launches).toBe(1);
});

test('full-photo editor shares manual revisions with inline captions', async ({ page, context }) => {
  const queue = await installCaptionFixture(context);
  await prepare(page, 2);
  await inline(page).locator('[data-caption-describe]').click();
  await expect.poll(() => queue.jobs.length).toBe(1);
  await inline(page).locator('[data-caption-enlarge]').click();
  const modal = page.locator('[data-caption-panel]');
  await modal.locator('[data-caption-text]').fill('Manual while waiting.');
  queue.jobs[0].state = 'completed'; await queue.refresh(page);
  await expect(modal.locator('[data-caption-status]')).toContainText('Ответ не применён');
  await page.keyboard.press('Escape');
  await expect(field(page)).toHaveValue('Manual while waiting.');
  await expect(inline(page).locator('[data-caption-enlarge]')).toBeFocused();
});

test('result connection failures do not fabricate a failed job', async ({ page }) => {
  let offline = false;
  await page.route('**/api/lora-training/jobs/lora-preview-running', route => offline ? route.fulfill({ status: 503, body: 'offline' }) : route.continue());
  await page.goto('/preview/lora-training?new=1&run=lora-preview-running'); await settlePage(page);
  await expect(page.locator('[data-lora-job]')).toHaveAttribute('data-job-state', 'running');
  offline = true;
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(page.locator('[data-training-connection]')).toContainText('Состояние обучения пока не обновлено');
  await expect(page.locator('[data-lora-job]')).toHaveAttribute('data-job-state', 'running');
  offline = false; await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(page.locator('[data-training-connection]')).toBeHidden();
});

test('result states and long names fit without exposing an unrelated run', async ({ page }, info) => {
  let state = 'queued';
  await page.route('**/api/lora-training/jobs/workspace-state', route => route.fulfill({ json: {
    id: 'workspace-state', name: 'Длинное название сохранённого обучения портретной LoRA для проверки результата',
    family_label: 'Krea2', base_model: 'krea2_raw_official_base_model.safetensors', state,
    state_label: { queued: 'В очереди', failed: 'Ошибка', completed: 'Готово', cancelled: 'Отменено' }[state],
    progress: state === 'completed' ? 100 : 0, stage: 'Подготовка', sample_count: 24, resolution: 768,
    concept_label: 'Персонаж', preset_label: 'Основной', max_train_steps: 1600,
    error: state === 'failed' ? 'Не удалось сохранить результат. Исходная версия набора сохранена.' : '',
    can_cancel: state === 'queued', cancel_url: '/train-lora/workspace-state/cancel',
    can_download: state === 'completed', download_url: '/train-lora/workspace-state/download',
    created_at: 1788768000000, dataset_snapshot_id: 'retained-source',
  } }));
  for (state of ['queued', 'failed', 'completed', 'cancelled']) {
    await page.goto('/preview/lora-training?run=workspace-state'); await settlePage(page);
    await expect(page.locator('[data-lora-job]')).toHaveAttribute('data-job-state', state);
    await expect(page.locator('[data-lora-job]')).toHaveCount(1);
    await expect(page.locator('[data-job-retention]')).toBeVisible({ visible: state === 'failed' });
    await expect(page.locator('[data-job-download]')).toHaveCount(state === 'completed' ? 1 : 0);
    await expect(page.locator('[data-job-cancel]')).toHaveCount(state === 'queued' ? 1 : 0);
    await assertNoViewportOverflow(page, `result ${state}`);
    await page.screenshot({ path: info.outputPath(`result-${state}.png`), fullPage: true });
  }
  await page.goto('/preview/lora-training?run=does-not-exist'); await settlePage(page);
  await expect(page.locator('[data-training-connection]')).toContainText('не найдено');
  await expect(page.locator('[data-lora-job]')).toHaveCount(0);
});

test('320px, 1280px and 200-percent reflow keep every stage usable', async ({ page, baseURL }, info) => {
  test.skip(info.project.name !== 'desktop-1440', 'additional viewport gate runs once');
  await prepare(page, 2);
  const inspect = async (page, prefix) => {
    for (const value of ['material', 'captions', 'training', 'result']) {
      await stage(page, value);
      await assertNoViewportOverflow(page, `${prefix} ${value}`);
      if (value === 'captions') {
        const clipped = await page.locator('.lora-dataset-item').evaluateAll(cards => cards.flatMap(card => {
          const bounds = card.getBoundingClientRect();
          if (!bounds.width) return [];
          return [...card.querySelectorAll('button')].filter(button => {
            const box = button.getBoundingClientRect();
            return box.left < bounds.left - 1 || box.right > bounds.right + 1;
          }).map(button => button.getAttribute('aria-label'));
        }));
        expect(clipped).toEqual([]);
      }
      const button = value === 'captions' ? inline(page).locator('[data-caption-save]') : value === 'training' ? page.locator('[data-lora-submit]') : page.locator('[data-training-step="material"]');
      await button.scrollIntoViewIfNeeded(); await expect(button).toBeInViewport();
      await page.screenshot({ path: info.outputPath(`${prefix}-${value}.png`) });
    }
  };
  for (const viewport of [{ width: 320, height: 568 }, { width: 1280, height: 900 }]) {
    await page.setViewportSize(viewport);
    await inspect(page, String(viewport.width));
  }
  const zoomContext = await page.context().browser().newContext({ baseURL, viewport: { width: 640, height: 450 }, deviceScaleFactor: 2, storageState: await page.context().storageState(), locale: 'ru-RU', colorScheme: 'dark' });
  try {
    const zoomed = await zoomContext.newPage();
    await zoomed.goto(page.url()); await settlePage(zoomed);
    await inspect(zoomed, 'zoom-200-equivalent');
  } finally { await zoomContext.close(); }
});
