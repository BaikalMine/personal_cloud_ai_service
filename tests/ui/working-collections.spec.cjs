const { test, expect } = require('@playwright/test');
const path = require('node:path');
const AxeBuilder = require('@axe-core/playwright').default;
const { installPreviewClock, settlePage, assertNoViewportOverflow, expectFocusInside, openStudioOptions, closeStudioOptions } = require('./helpers.cjs');
const studio = page => page.locator('[data-collection-studio]');
const gallery = page => page.locator('[data-collection-gallery]');
const status = page => studio(page).locator('[data-collection-status]');
const read = async (page, id) => (await page.request.get(`/generate/library/collections/context?collection_id=${id}`)).json();
const open = async (page, path = '/preview/generate') => {
  await installPreviewClock(page); await page.goto(path); await settlePage(page);
  if (await studio(page).count()) await expect(studio(page).locator('[data-collection-select]')).toBeEnabled();
};
const select = async (page, id) => {
  await openStudioOptions(page, "saving");
  await studio(page).locator('[data-collection-select]').selectOption(id);
  if (id) await expect(studio(page).locator('[data-collection-save]')).toBeEnabled();
};
const save = async page => {
  await openStudioOptions(page, "saving");
  await studio(page).locator('[data-collection-save]').click();
  await expect(status(page)).toContainText('сохранены');
};
const restore = async page => {
  await openStudioOptions(page, "saving");
  page.once('dialog', dialog => dialog.accept());
  await studio(page).locator('[data-collection-open]').click();
};
const watchWrites = page => {
  const calls = [];
  page.on('request', request => { if (request.method() === 'POST' && new URL(request.url()).pathname === '/generate/library/collections/context') calls.push(new URLSearchParams(request.postData())); });
  return calls;
};

test('collection selection never replaces prompt; save and explicit open restore full settings', async ({ page }) => {
  const errors = []; page.on('pageerror', error => errors.push(error.message));
  await open(page); await page.locator('#positive-prompt').fill('My collection prompt');
  await select(page, '11'); await expect(page.locator('#positive-prompt')).toHaveValue('My collection prompt');
  await select(page, '12'); await expect(studio(page).locator('[data-collection-open]')).toBeDisabled();
  await openStudioOptions(page, "lora");
  await page.locator('.krea-lora-row select[name="lora_1"]').selectOption('Krea2-realism-V2.safetensors');
  await page.locator('.krea-lora-row input[name="lora_model_strength_1"]').fill('0.65');
  await openStudioOptions(page, "sampling");
  await page.locator('input[name="seed"]:enabled').fill('13579');
  await openStudioOptions(page, "processing");
  await page.locator('input[name="detail_enabled"]').uncheck();
  await save(page);
  const stored = (await read(page, '12')).collection;
  expect(stored.values.positive_prompt).toBe('My collection prompt');
  expect(stored.values.collection_id).toBeUndefined();
  expect(stored.values.lora_1).toBe('Krea2-realism-V2.safetensors');
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#positive-prompt').fill('Temporary edit');
  await openStudioOptions(page, "processing");
  await page.locator('input[name="detail_enabled"]').check();
  await restore(page); await expect(status(page)).toContainText('открыты');
  await expect(page.locator('#positive-prompt')).toHaveValue('My collection prompt');
  await expect(page.locator('input[name="detail_enabled"]')).not.toBeChecked();
  await expect(page.locator('input[name="seed"]:enabled')).toHaveValue('13579');
  await page.reload(); await settlePage(page);
  await expect(studio(page).locator('[data-collection-select]')).toHaveValue('12');
  await expect(page.locator('#positive-prompt')).toHaveValue('My collection prompt');
  expect(errors).toEqual([]);
});

test('collection saves gallery references and restores their roles', async ({ page }) => {
  await open(page); await page.getByRole('button', { name: /^Видео$/ }).click();
  await page.locator('#minimax-video-mode label').filter({ hasText: 'По референсам' }).click();
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole('button', { name: 'Выбрать AI-Gateway-Krea2-product.png', exact: true }).click();
  await page.locator('[data-image-slot="1"] [data-image-role]').selectOption('background');
  await page.locator('#positive-prompt').fill('A slow camera movement'); await select(page, '12'); await save(page);
  const stored = (await read(page, '12')).collection;
  expect(stored.assets).toHaveLength(1); expect(stored.assets[0].available).toBe(true);
  expect(stored.assets[0].url).toMatch(/^\/generate\/draft\/asset\?id=/);
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('[data-image-slot="1"] [data-remove-image]').click();
  await restore(page); await expect(status(page)).toContainText('открыты');
  await expect(page.locator('[data-image-slot="1"] [data-image-name]')).toHaveText('AI-Gateway-Krea2-product.png');
  await expect(page.locator('[data-image-slot="1"] [data-image-role]')).toHaveValue('background');
});

test('cancel opening leaves editor and server draft unchanged', async ({ page }) => {
  const calls = watchWrites(page); await open(page); await select(page, '11');
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#positive-prompt').fill('Keep this prompt');
  await openStudioOptions(page, "saving");
  page.once('dialog', dialog => dialog.dismiss()); await studio(page).locator('[data-collection-open]').click();
  await expect(page.locator('#positive-prompt')).toHaveValue('Keep this prompt');
  expect(calls).toHaveLength(0);
});

test('lost open acknowledgement requires explicit refresh and never silently overwrites local text', async ({ page }) => {
  const calls = watchWrites(page);
  await page.route('**/generate/library/collections/context', async route => {
    if (new URLSearchParams(route.request().postData()).get('action') !== 'open') return route.fallback();
    await route.fetch(); await route.abort('failed');
  });
  await open(page); await select(page, '11');
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#positive-prompt').fill('Local text survives lost reply');
  await restore(page); await expect(status(page)).toContainText('неизвестен');
  await expect(studio(page).locator('[data-collection-open]')).toBeDisabled();
  await expect(page.locator('#positive-prompt')).toHaveValue('Local text survives lost reply');
  expect(calls.filter(call => call.get('action') === 'open')).toHaveLength(1);
  await studio(page).locator('[data-collection-refresh]').click();
  await expect(page.locator('#generation-draft-remote')).toBeVisible();
  await expect(page.locator('#positive-prompt')).toHaveValue('Local text survives lost reply');
  expect(calls.filter(call => call.get('action') === 'open')).toHaveLength(1);
});

test('edits made during open keep both local text and keyboard focus', async ({ page }) => {
  let release, received = false; const gate = new Promise(resolve => { release = resolve; });
  await page.route('**/generate/library/collections/context', async route => {
    if (new URLSearchParams(route.request().postData()).get('action') !== 'open') return route.fallback();
    const response = await route.fetch(); received = true; await gate; await route.fulfill({ response });
  });
  await open(page); await select(page, '11'); await restore(page); await expect.poll(() => received).toBe(true);
  await closeStudioOptions(page, { mobileOnly: true });
  const prompt = page.locator('#positive-prompt');
  await prompt.fill('Typed while collection was opening');
  await expect(prompt).toBeFocused();
  release();
  await expect(status(page)).toContainText('Есть новые правки');
  await expect(prompt).toHaveValue('Typed while collection was opening');
  if (await page.locator('#studio-settings:modal').isVisible()) {
    await expectFocusInside(page, '#studio-settings');
  } else {
    await expect(prompt).toBeFocused();
  }
  await expect(page.locator('#generation-draft-remote')).toBeVisible();
});

test('unavailable saved workflow is rejected before the open mutation', async ({ page }) => {
  const calls = watchWrites(page);
  await page.route('**/generate/library/collections/context?*', async route => {
    const response = await route.fetch(), payload = await response.json();
    payload.collection.values.generation_workflow = 'removed-workflow'; await route.fulfill({ response, json: payload });
  });
  await open(page); await select(page, '11');
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#positive-prompt').fill('Unchanged draft');
  await openStudioOptions(page, "saving");
  await studio(page).locator('[data-collection-open]').click();
  await expect(status(page)).toContainText('недоступна');
  await expect(page.locator('#positive-prompt')).toHaveValue('Unchanged draft'); expect(calls).toHaveLength(0);
});

test('missing collection retains destination identity until explicit deselection', async ({ page }) => {
  await open(page); await select(page, '12');
  const response = await page.request.post('/generate/library/collections/delete', { form: { collection_id: '12' } }); expect(response.ok()).toBe(true);
  await studio(page).locator('[data-collection-refresh]').click(); await expect(status(page)).toContainText('недоступна');
  await expect(page.locator('#generation-collection-id')).toHaveValue('12');
  await expect(studio(page).locator('[data-collection-save]')).toBeDisabled();
  await select(page, ''); await expect(page.locator('#generation-collection-id')).toHaveValue('');
});

test('empty gallery can create a collection and enter the studio without opening settings', async ({ page }) => {
  await open(page, '/preview/gallery-empty');
  if (await page.locator('.media-library-collections').getAttribute('open') === null) await page.locator('.media-library-collections > summary').click();
  await page.locator('[data-gallery-collection-create] input[name="name"]').fill('Новая серия');
  await page.locator('[data-gallery-collection-create] button').click();
  await expect(gallery(page).locator('[data-collection-title]')).toHaveText('Новая серия');
  await expect(gallery(page).locator('[data-collection-empty]')).toBeVisible();
  await expect(page.locator('[data-gallery-item]')).toHaveCount(0);
  await assertNoViewportOverflow(page, 'empty working collection');
  await gallery(page).locator('[data-collection-studio-link]').click(); await settlePage(page);
  await expect(studio(page).locator('[data-collection-select]')).toHaveValue('13');
  await expect(page.locator('#positive-prompt')).toHaveValue('');
  await expect(studio(page).locator('[data-collection-open]')).toBeDisabled();
});

test('rename conflict preserves the proposed name, refreshes explicitly and restores focus', async ({ page, context }) => {
  await open(page, '/preview/gallery?collection=11');
  const other = await context.newPage(); await open(other, '/preview/gallery?collection=11');
  await gallery(page).locator('[data-collection-rename]').click();
  await page.locator('input[data-collection-name]').fill('Моё название');
  await gallery(other).locator('[data-collection-rename]').click(); await other.locator('input[data-collection-name]').fill('Другая вкладка');
  await other.locator('[data-collection-dialog-submit]').click(); await expect(gallery(other).locator('[data-collection-title]')).toHaveText('Другая вкладка');
  await page.locator('[data-collection-dialog-submit]').click();
  await expect(page.locator('[data-collection-dialog-status]')).toContainText('изменена');
  await expect(page.locator('[data-collection-dialog-submit]')).toBeDisabled();
  await page.locator('[data-collection-dialog-refresh]').click();
  await expect(page.locator('[data-collection-dialog-status]')).toContainText('Другая вкладка');
  await expect(page.locator('input[data-collection-name]')).toHaveValue('Моё название');
  await page.locator('[data-collection-dialog-submit]').click();
  await expect(gallery(page).locator('[data-collection-title]')).toHaveText('Моё название');
  await expect(page.locator('[data-gallery-collection-filter="11"] span')).toHaveText('Моё название');
  await expect(gallery(page).locator('[data-collection-rename]')).toBeFocused(); await other.close();
});

test('unknown create response is reconciled without duplicate POST', async ({ page }) => {
  let writes = 0;
  await page.route('**/generate/library/collections', async route => {
    if (route.request().method() !== 'POST') return route.fallback();
    writes++; await route.fetch(); await route.abort('failed');
  });
  await open(page);
  await openStudioOptions(page, "saving");
  await studio(page).locator('[data-collection-create]').click();
  await page.locator('input[data-collection-name]').fill('Серия после обрыва'); await page.locator('input[data-collection-name]').press('Enter');
  await expect(page.locator('[data-collection-dialog-status]')).toContainText('неизвестен');
  await expect(page.locator('[data-collection-dialog-submit]')).toBeDisabled();
  await page.locator('[data-collection-dialog-refresh]').click();
  await expect(page.locator('[data-collection-name-dialog]')).not.toBeVisible();
  await expect(studio(page).locator('[data-collection-select]')).toHaveValue('13'); expect(writes).toBe(1);
});

test('expired and untrusted source URLs never become active links or images', async ({ page }) => {
  await page.route('**/generate/library/collections/context?*', async route => {
    const response = await route.fetch(), payload = await response.json();
    payload.collection.assets = [{ name: 'Истёкший исходник', field: 'input_image', available: false, url: '/generate/draft/asset?id=expired' }, { name: 'Чужой адрес', field: 'input_image_2', available: true, url: 'https://invalid.example/private.png' }];
    await route.fulfill({ response, json: payload });
  });
  await open(page, '/preview/gallery?collection=11');
  await expect(gallery(page).locator('[data-collection-assets] li')).toHaveCount(2);
  await expect(gallery(page).locator('[data-collection-assets] a, [data-collection-assets] img')).toHaveCount(0);
  await expect(gallery(page).locator('[data-collection-assets]')).toContainText('Нужна замена');
});

test('collection list failure leaves editor and draft usable', async ({ page }) => {
  await page.route('**/generate/library/collections', route => route.fulfill({ status: 503, json: { error: 'Список временно недоступен' } }));
  await open(page); await expect(status(page)).toContainText('недоступен');
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#positive-prompt').fill('Independent saved draft');
  await openStudioOptions(page, "saving"); await page.locator('#generation-draft-save').click();
  await expect(page.locator('#generation-draft-status')).toHaveText('Сохранено');
});

for (const theme of ['light', 'dark']) test(`collection context visual and accessibility checks in ${theme}`, async ({ page, browserName }, info) => {
  const errors = []; page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(value => localStorage.setItem('ai_gateway_theme', value), theme);
  await open(page, '/preview/gallery?collection=11');
  await expect(gallery(page).locator('[data-collection-title]')).toHaveText('Портреты');
  await expect.poll(() => gallery(page).locator('[data-collection-assets] img').evaluate(image => image.complete && image.naturalWidth > 0)).toBe(true);
  await assertNoViewportOverflow(page, `working collection ${theme}`);
  expect((await new AxeBuilder({ page }).include('[data-collection-gallery]').analyze()).violations).toEqual([]);
  if (browserName === 'chromium') await expect(gallery(page)).toHaveScreenshot(`collection-context-${theme}.png`, { stylePath: path.join(__dirname, 'component-visual-stability.css') });
  await page.screenshot({ path: info.outputPath(`collection-gallery-${theme}.png`), fullPage: true });
  await gallery(page).locator('[data-collection-rename]').click();
  await page.locator('input[data-collection-name]').fill('Серия_с_очень_длинным_названием_для_проверки_узкого_экрана_и_переноса');
  expect((await new AxeBuilder({ page }).include('[data-collection-name-dialog]').analyze()).violations).toEqual([]);
  await page.screenshot({ path: info.outputPath(`collection-name-${theme}.png`) });
  await page.locator('[data-collection-dialog-submit]').click();
  await assertNoViewportOverflow(page, `long collection name ${theme}`);
  await gallery(page).locator('[data-collection-studio-link]').click(); await settlePage(page);
  await expect(studio(page).locator('[data-collection-select]')).toHaveValue('11');
  await openStudioOptions(page, "saving");
  await expect(studio(page).locator('[data-collection-record]')).toBeVisible();
  await assertNoViewportOverflow(page, `studio collection ${theme}`);
  expect((await new AxeBuilder({ page }).include('[data-collection-studio]').analyze()).violations).toEqual([]);
  await expect(studio(page).locator('h2')).toHaveCSS('width', '1px');
  if (browserName === 'chromium') await expect(studio(page)).toHaveScreenshot(`collection-editor-${theme}.png`, { stylePath: path.join(__dirname, 'component-visual-stability.css') });
  await page.screenshot({ path: info.outputPath(`collection-studio-${theme}.png`), fullPage: true });
  if (info.project.name === 'desktop-1440') for (const viewport of [{ width: 320, height: 740 }, { width: 640, height: 450 }]) {
    await page.setViewportSize(viewport); await assertNoViewportOverflow(page, `collection width ${viewport.width}`);
    await studio(page).scrollIntoViewIfNeeded(); await page.screenshot({ path: info.outputPath(`collection-${theme}-${viewport.width}.png`) });
  }
  expect(errors).toEqual([]);
});
