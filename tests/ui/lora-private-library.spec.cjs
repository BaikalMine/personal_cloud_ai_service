const { test, expect } = require('@playwright/test');
const path = require('node:path');
const script = path.join(__dirname, '../../internal/gateway/static/lora-library.js');
const css = path.join(__dirname, '../../internal/gateway/static/lora-library.css');
const id = 'synthetic-training-001';

async function fixture(page, enabled, reviewStatus = 200) {
  const writes = [];
  await page.route('http://localhost/', route => route.fulfill({ contentType: 'text/html', body: '<!doctype html>' }));
  await page.route('http://localhost/api/**', async route => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === '/api/tasks') return route.fulfill({ json: { tasks: [{ id, name: 'Synthetic LoRA', state: 'completed' }], total: 1, revision: 1, access: { training: true } } });
    if (url.pathname === '/api/tasks/detail') return route.fulfill({ json: { id, training: { id, name: 'Synthetic LoRA', state: 'completed' } } });
    if (url.pathname.includes('/passports/')) return route.fulfill({ json: { job_id: id, requested_parameters: {} } });
    if (url.pathname.endsWith('/verifications')) return route.fulfill({ json: { source_id: id, items: [] } });
    if (url.pathname.endsWith('/description')) { writes.push(Object.fromEntries(new URLSearchParams(req.postData()))); return route.fulfill({ json: { saved: true, visibility: 'private', preview_revision: 3 } }); }
    if (url.pathname.endsWith('/preview')) return route.fulfill({ contentType: 'image/png', body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aXcAAAAASUVORK5CYII=', 'base64') });
    if (url.pathname.includes('/private-review/')) return route.fulfill(reviewStatus === 200 ? { json: { description: 'Synthetic draft', preview_revision: 2, result_revision: 3, result_sha256: 'a'.repeat(64), sensitive: false, visual_pending: false } } : { status: reviewStatus, json: { error: 'unavailable' } });
    return route.fulfill({ status: 404 });
  });
  await page.goto('http://localhost/');
  await page.evaluate(() => sessionStorage.clear());
  await page.setContent(`<main data-lora-library data-owner="1" data-csrf="synthetic-token" data-private-selection-enabled="${enabled}"><form data-library-filters><input type="radio" name="view" value="loras" checked><input type="radio" name="view" value="datasets"><input name="search" type="search"><select name="state"><option value=""></option></select></form><span data-library-state-field></span><span data-library-placeholder></span><span data-library-count></span><span data-library-loaded></span><p data-library-error hidden></p><div data-library-list></div><button data-library-more></button><button data-library-refresh></button><dialog data-library-inspector><h2 id="lora-library-title" tabindex="-1"></h2><button data-library-close></button><div data-library-body></div><div data-library-actions></div></dialog></main>`);
  await page.evaluate(() => { window.AIGatewayTasks = { status: () => ({ label: 'Готово', tone: 'success' }) }; });
  await page.addStyleTag({ path: css }); await page.addScriptTag({ path: script });
  await page.locator(`[data-library-id="${id}"]`).click();
  return writes;
}

test('owner views and saves a private draft', async ({ page }) => {
  const writes = await fixture(page, true);
  const input = page.getByLabel('Приватный черновик описания');
  await expect(input).toHaveValue('Synthetic draft');
  await expect(page.getByAltText('Выбранное приватное превью LoRA')).toBeVisible();
  await input.fill('Edited synthetic draft');
  await page.getByRole('button', { name: 'Сохранить черновик' }).click();
  await expect(page.locator('.lora-private-description')).toContainText('Черновик сохранён. Видно только вам.');
  expect(writes).toEqual([{ csrf: 'synthetic-token', preview_revision: '2', result_revision: '3', result_sha256: 'a'.repeat(64), description: 'Edited synthetic draft' }]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
});

function expectNoPrivateContent(page) {
  return Promise.all([
    expect(page.getByLabel('Приватный черновик описания')).toHaveCount(0),
    expect(page.getByAltText('Выбранное приватное превью LoRA')).toHaveCount(0),
    expect(page.getByRole('button', { name: 'Сохранить черновик' })).toHaveCount(0),
  ]);
}

test('disabled review never fetches private content and preserves checkpoint preview', async ({ page }) => {
  const requests = [];
  page.on('request', request => { if (request.url().includes('/private-review/')) requests.push(request.url()); });
  await fixture(page, false);
  await expect(page.getByRole('heading', { name: 'Тестовое превью LoRA' })).toBeVisible();
  await expectNoPrivateContent(page);
  expect(requests).toHaveLength(0);
});

test('a foreign review response never renders private content', async ({ page }) => {
  const review = page.waitForResponse(response => response.url().endsWith('/private-review/' + id));
  await fixture(page, true, 404);
  expect((await review).status()).toBe(404);
  await expect(page.getByRole('heading', { name: 'Приватное превью', exact: true })).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Тестовое превью LoRA' })).toBeVisible();
  await expectNoPrivateContent(page);
});

test('a changed result preserves the unsaved draft', async ({ page }) => {
  await fixture(page, true);
  await page.route('http://localhost/api/lora-training/private-review/*/description', route => route.fulfill({ status: 409, json: { error: 'conflict' } }));
  const input = page.getByLabel('Приватный черновик описания');
  await input.fill('Unsaved synthetic draft');
  await page.getByRole('button', { name: 'Сохранить черновик' }).click();
  await expect(page.locator('.lora-private-description')).toContainText('Результат изменился.');
  await expect(input).toHaveValue('Unsaved synthetic draft');
});
