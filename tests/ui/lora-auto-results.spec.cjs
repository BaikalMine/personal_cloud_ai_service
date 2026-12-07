const { test, expect } = require('@playwright/test');
const path = require('node:path');
const script = path.join(__dirname, '../../internal/gateway/static/lora-auto-results.js');
const css = path.join(__dirname, '../../internal/gateway/static/lora-auto-results.css');

async function openFixture(page, reply) {
  await page.route('http://localhost/', route => route.fulfill({ contentType: 'text/html', body: '<!doctype html>' }));
  await page.route('http://localhost/api/lora-training/auto-results/*', route => route.fulfill(reply));
  await page.goto('http://localhost/');
  await page.setContent('<main data-lora-training-page data-csrf="synthetic-token"><section data-auto-results hidden><header><h3>Результаты автопроверки</h3><p data-auto-results-status></p><button data-auto-results-refresh>Обновить</button></header><div data-auto-results-list></div><p data-auto-selection-note></p></section></main>');
  await page.addStyleTag({ path: css }); await page.addScriptTag({ path: script });
  await page.evaluate(() => document.querySelector('main').dispatchEvent(new CustomEvent('lora-training-state', { detail: { id: 'synthetic-job-0001', state: 'completed' } })));
}

test('shows only returned results and keeps saving unavailable', async ({ page }) => {
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', models: [
    { model: 'Model A', state: 'available', comparison: '/generate?lora_comparison=synthetic-batch-001' },
    { model: 'Model B', state: 'budget_exhausted' }, { model: 'Model C', state: 'available', comparison: 'https://example.org/generate?lora_comparison=other' },
    { model: 'Model D', state: 'skipped', reason: 'Несовместимая архитектура' }, { model: 'Model E', state: 'failed', assessment_state: 'failed' }
  ] } });
  const panel = page.locator('[data-auto-results]');
  await expect(panel).toContainText('Сохранение пока недоступно');
  await expect(panel).toContainText('Не запущено: исчерпан лимит');
  await expect(panel).toContainText('Несовместимая архитектура');
  await expect(panel).toContainText('Ошибка генерации');
  await expect(panel).toContainText('Ошибка оценки');
  await expect(panel.getByRole('link', { name: 'Открыть сравнение' })).toHaveCount(1);
  await expect(panel.getByRole('button', { name: 'Выбрать превью и описание' })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
});

test('selects only a confirmed assessment using the real API contract', async ({ page }) => {
  const calls = [];
  await page.route('http://localhost/api/lora-training/auto-select/*', async route => {
    calls.push(new URLSearchParams(route.request().postData()));
    await route.fulfill({ json: { saved: true, created: true, visibility: 'private' } });
  });
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', selection_enabled: true, models: [
    { model: 'Model A', state: 'available', assessment_state: 'needs_review', assessment_description: 'Синтетическое описание', result_revision: 2, result_sha256: 'a'.repeat(64), can_select: true },
    { model: 'Model B', state: 'available', assessment_state: 'unavailable', can_select: false }
  ] } });
  const panel = page.locator('[data-auto-results]');
  await expect(panel).toContainText('Синтетическое описание');
  await panel.getByRole('button', { name: 'Выбрать превью и описание' }).click();
  await expect(panel).toContainText('Превью и черновик сохранены приватно.');
  expect(calls).toHaveLength(1);
  expect(Object.fromEntries(calls[0])).toEqual({ csrf: 'synthetic-token', model: 'Model A', result_revision: '2', result_sha256: 'a'.repeat(64) });
});

test('shows a recoverable failure', async ({ page }) => {
  await openFixture(page, { status: 503, body: '{}' });
  await expect(page.locator('[data-auto-results-status]')).toContainText('Не удалось загрузить');
  await expect(page.locator('[data-auto-results-refresh]')).toBeEnabled();
});

test('does not claim success when the assessment changes', async ({ page }) => {
  await page.route('http://localhost/api/lora-training/auto-select/*', route => route.fulfill({ status: 409, json: { error: 'Оценка изменилась. Обновите результаты.' } }));
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', selection_enabled: true, models: [
    { model: 'Model A', state: 'available', assessment_state: 'needs_review', assessment_description: 'Синтетическое описание', result_revision: 2, result_sha256: 'a'.repeat(64), can_select: true }
  ] } });
  const panel = page.locator('[data-auto-results]');
  await panel.getByRole('button', { name: 'Выбрать превью и описание' }).click();
  await expect(panel).toContainText('Оценка изменилась. Обновите результаты.');
  await expect(panel).not.toContainText('Превью и черновик сохранены приватно.');
});

test('retained preview remains reachable after generation expires', async ({ page }) => {
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', selection_enabled: true, models: [
    { model: 'Model A', state: 'unavailable', private_preview: true, can_select: false }
  ] } });
  const panel = page.locator('[data-auto-results]');
  await expect(panel).toContainText('Результат недоступен');
  await expect(panel.getByRole('link', { name: 'Открыть сохранённое превью' })).toHaveAttribute('href', '/api/lora-training/private-review/synthetic-job-0001/preview');
  await expect(panel.getByRole('button', { name: 'Выбрать превью и описание' })).toHaveCount(0);
});

test('reports partial coverage without implying all assessments are complete', async ({ page }) => {
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', status: 'partial', selection_enabled: false,
    coverage: { total: 3, generated: 1, pending: 0, skipped: 1, budget_exhausted: 1, failed: 0, cancelled: 0, unavailable: 0 },
    models: [{ model: 'A', state: 'available', coverage: 'generated' }, { model: 'B', state: 'skipped', coverage: 'skipped' }, { model: 'C', state: 'budget_exhausted', coverage: 'budget_exhausted' }] } });
  await expect(page.locator('[data-auto-results-status]')).toContainText('Доступна только часть результатов');
  await expect(page.locator('[data-auto-results-status]')).toContainText('пропущены: 1');
  await expect(page.locator('[data-auto-results-status]')).toContainText('не запущены из-за лимита: 1');
  await expect(page.locator('[data-auto-results-list]')).toContainText('Сохранённая оценка отсутствует.');
  await expect(page.locator('[data-auto-results-list]')).toContainText('Покрытие: Модель пропущена');
});

test('pending and incomplete summaries do not imply full coverage', async ({ page }) => {
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', status: 'in_progress', selection_enabled: false,
    coverage: { total: 2, generated: 1, pending: 1, skipped: 0, budget_exhausted: 0, failed: 0, cancelled: 0, unavailable: 0 },
    models: [{ model: 'A', state: 'available', coverage: 'generated' }, { model: 'B', state: 'unknown', coverage: 'pending' }] } });
  await expect(page.locator('[data-auto-results-status]')).toContainText('Проверка не завершена.');
  await expect(page.locator('[data-auto-results-status]')).not.toContainText('для всех моделей');
  await expect(page.locator('[data-auto-results-list]')).toContainText('Состояние запуска не подтверждено');
});

test('shows a durable pre-upload cancellation without offering retry', async ({ page }) => {
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', status: 'in_progress', selection_enabled: false,
    coverage: { total: 2, generated: 0, pending: 1, skipped: 0, budget_exhausted: 0, failed: 0, cancelled: 1, unavailable: 0 },
    models: [{ model: 'A', state: 'cancelled', coverage: 'cancelled', reason: 'Отменено до загрузки референса.' }, { model: 'B', state: 'unknown', coverage: 'pending' }] } });
  const list = page.locator('[data-auto-results-list]');
  await expect(list).toContainText('Проверка отменена');
  await expect(list).toContainText('Отменено до загрузки референса.');
  await expect(list).toContainText('Состояние запуска не подтверждено');
  await expect(list.getByRole('button', { name: /повтор/i })).toHaveCount(0);
});

test('retries only an explicitly retryable model', async ({ page }) => {
  const calls = [];
  await page.route('http://localhost/api/lora-training/auto-retry/*', async route => { calls.push(new URLSearchParams(route.request().postData())); await route.fulfill({ json: { accepted: true, state: 'pending' } }); });
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', status: 'in_progress', selection_enabled: false,
    coverage: { total: 2, generated: 0, pending: 1, skipped: 0, budget_exhausted: 0, failed: 1, cancelled: 0, unavailable: 0 },
    models: [{ model: 'A', state: 'failed', coverage: 'failed', can_retry: true }, { model: 'B', state: 'unknown', coverage: 'pending', can_retry: false }] } });
  const actions = page.getByRole('button', { name: 'Повторить проверку' });
  await expect(actions).toHaveCount(1);
  await actions.click();
  await expect.poll(() => calls.length).toBe(1);
  expect(Object.fromEntries(calls[0])).toEqual({ csrf: 'synthetic-token', model: 'A' });
});

test('rejects an aggregate that contradicts its counts', async ({ page }) => {
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', status: 'all_generated',
    coverage: { total: 2, generated: 1, pending: 0, skipped: 1, budget_exhausted: 0, failed: 0, cancelled: 0, unavailable: 0 },
    models: [{ model: 'A', state: 'available', coverage: 'generated' }, { model: 'B', state: 'skipped', coverage: 'skipped' }] } });
  await expect(page.locator('[data-auto-results-status]')).toContainText('Полнота результатов неизвестна');
  await expect(page.locator('[data-auto-results-status]')).not.toContainText('для всех моделей');
});

test('rejects counts that contradict a model state', async ({ page }) => {
  await openFixture(page, { json: { job_id: 'synthetic-job-0001', status: 'all_generated',
    coverage: { total: 2, generated: 2, pending: 0, skipped: 0, budget_exhausted: 0, failed: 0, cancelled: 0, unavailable: 0 },
    models: [{ model: 'A', state: 'available', coverage: 'generated' }, { model: 'B', state: 'skipped', coverage: 'skipped' }] } });
  await expect(page.locator('[data-auto-results-status]')).toContainText('Полнота результатов неизвестна');
});
