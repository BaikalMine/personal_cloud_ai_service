const { test, expect } = require('@playwright/test');
const path = require('node:path');
const script = path.join(__dirname, '../../internal/gateway/static/model-library.js');

async function openFixture(page, enabled) {
  const calls = [];
  await page.route('http://localhost/', route => route.fulfill({ contentType: 'text/html', body: '<!doctype html>' }));
  await page.route('http://localhost/models/api/**', async route => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname.endsWith('/catalog')) return route.fulfill({ json: { page: 1, pages: 1, total: 1, items: [{ name: 'Synthetic group', own_trained: true, versions: [{ name: 'Other version', filename: 'other.safetensors', token: 'other', size: 10, own_trained: false }, { name: 'Owned version', filename: 'own.safetensors', token: 'owned', size: 10, own_trained: true }] }] } });
    if (url.pathname.endsWith('/base-models')) return route.fulfill({ json: { base_models: [] } });
    if (url.pathname.endsWith('/item')) return route.fulfill({ json: { description: 'Public metadata' } });
    if (url.pathname.endsWith('/private-review')) { calls.push(url.searchParams.get('token')); return route.fulfill({ json: { description: 'Synthetic private draft', preview_revision: 1, result_revision: 2, result_sha256: 'a'.repeat(64), sensitive: false, visual_pending: false } }); }
    if (url.pathname.endsWith('/private-preview')) return route.fulfill({ contentType: 'image/png', body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aXcAAAAASUVORK5CYII=', 'base64') });
    if (url.pathname.endsWith('/private-description')) { calls.push(Object.fromEntries(new URLSearchParams(req.postData()))); return route.fulfill({ json: { saved: true, visibility: 'private', preview_revision: 2 } }); }
    return route.fulfill({ status: 404 });
  });
  await page.goto('http://localhost/');
  await page.setContent(`<main data-model-library data-owner="1" data-admin="false" data-csrf="fixture" data-private-selection-enabled="${enabled}"><form data-filters><select name="kind"><option value="loras">LoRA</option></select><select name="base"></select></form><p id="model-base-status"></p><p data-message></p><div data-catalog></div><span data-count></span><span data-page></span><button data-refresh></button><button data-prev></button><button data-next></button><dialog data-detail><h2 id="model-detail-title"></h2><button data-close></button><label data-installed-versions>Установленная версия или файл<select data-installed-version></select></label><div data-detail-media></div><dl data-detail-facts></dl><section data-private-review hidden></section><p data-description></p><section data-words-section><span data-words></span><button data-copy-words></button></section><a data-civitai-link></a><p data-message></p></dialog></main>`);
  await page.addScriptTag({ path: script });
  await page.locator('.model-card button').first().click();
  return calls;
}

test('private review follows the selected owned version only', async ({ page }) => {
  const calls = await openFixture(page, true);
  await expect(page.locator('[data-private-review]')).toBeHidden();
  expect(calls).toEqual([]);
  await page.getByLabel('Установленная версия или файл').selectOption('1');
  await expect(page.getByLabel('Приватный черновик описания')).toHaveValue('Synthetic private draft');
  await expect(page.getByAltText('Ваше приватное превью LoRA')).toBeVisible();
  await page.getByLabel('Приватный черновик описания').fill('Updated synthetic draft');
  await page.getByRole('button', { name: 'Сохранить черновик' }).click();
  await expect(page.locator('[data-private-review]')).toContainText('Черновик сохранён');
  expect(calls[0]).toBe('owned');
  expect(calls[1]).toEqual({ csrf: 'fixture', preview_revision: '1', result_revision: '2', result_sha256: 'a'.repeat(64), description: 'Updated synthetic draft' });
  await page.getByLabel('Установленная версия или файл').selectOption('0');
  await expect(page.locator('[data-private-review]')).toBeHidden();
});

test('disabled flag never requests a private review', async ({ page }) => {
  const calls = await openFixture(page, false);
  await page.getByLabel('Установленная версия или файл').selectOption('1');
  await expect(page.locator('[data-private-review]')).toBeHidden();
  expect(calls).toEqual([]);
});
