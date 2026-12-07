const { test, expect } = require('@playwright/test');
const { installPreviewClock, settlePage, openStudioOptions, closeStudioOptions } = require('./helpers.cjs');
const host = page => page.locator('[data-collection-studio]');
const open = async page => {
  await installPreviewClock(page);
  await page.route('**/generate/preflight', route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.goto('/preview/generate'); await settlePage(page);
  await expect(host(page).locator('[data-collection-select]')).toBeEnabled();
};
const choose = async (page, id = '12') => {
  await openStudioOptions(page, "saving");
  await host(page).locator('[data-collection-select]').selectOption(id);
  await expect(host(page).locator('[data-collection-save]')).toBeEnabled();
};

test('the hidden section heading stays inside the scroller and does not extend the page', async ({ page }, info) => {
  await open(page);
  await openStudioOptions(page, "saving");
  expect(await host(page).locator('h2').evaluate(element => element.offsetParent === element.closest('[data-collection-studio]'))).toBe(true);
  if (['mobile-390', 'tablet-768'].includes(info.project.name)) {
    const size = await page.evaluate(() => ({ document: document.documentElement.scrollHeight, viewport: innerHeight }));
    expect(size.document).toBeLessThanOrEqual(size.viewport + 24);
  }
});

test('save waits for the existing upload and binds it exactly once', async ({ page }) => {
  let release, uploads = 0; const gate = new Promise(resolve => { release = resolve; });
  const mutations = [];
  page.on('request', request => { if (request.method() === 'POST' && new URL(request.url()).pathname === '/generate/library/collections/context') mutations.push(request.postData()); });
  await page.route('**/generate/upload/audio', async route => {
    uploads++; await gate; await route.fulfill({ json: { name: 'voice.wav', subfolder: 'users/preview' } });
  });
  await open(page); await page.getByRole('button', { name: /^Видео$/ }).click();
  await page.locator('#minimax-video-mode label').filter({ hasText: 'По референсам' }).click();
  await page.locator('#positive-prompt').fill('Voice and a slow camera pan');
  await choose(page);
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#minimax-audio-file').setInputFiles({ name: 'voice.wav', mimeType: 'audio/wav', buffer: Buffer.from('isolated upload fixture') });
  await openStudioOptions(page, "saving");
  await host(page).locator('[data-collection-save]').click(); await expect.poll(() => uploads).toBe(1);
  expect(mutations).toHaveLength(0); await expect(host(page).locator('[data-collection-save]')).toBeDisabled();
  release(); await expect(host(page).locator('[data-collection-status]')).toContainText('сохранены');
  expect(uploads).toBe(1); expect(mutations).toHaveLength(1);
  const payload = await (await page.request.get('/generate/library/collections/context?collection_id=12')).json();
  expect(payload.collection.assets).toEqual([expect.objectContaining({ field: 'input_audio', name: 'voice.wav', available: true })]);
});

for (const kind of ['single', 'batch']) for (const selected of [true, false]) test(`${kind} launch ${selected ? 'includes collection destination' : 'omits an empty collection destination'}`, async ({ page }) => {
  const launches = [];
  const endpoint = kind === 'single' ? '/generate/run' : '/generate/batches';
  await page.route(`**${endpoint}`, async route => {
    if (route.request().method() !== 'POST') return route.fallback();
    launches.push(new URLSearchParams(route.request().postData()));
    await route.fulfill({ status: 400, json: { error: 'Isolated request capture; no GPU launch' } });
  });
  await open(page);
  if (selected) await choose(page);
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#positive-prompt').fill('A test portrait for this collection');
  if (kind === 'batch') {
    await openStudioOptions(page, "series");
    await page.locator('#generation-batch-enabled').check();
    await page.locator('#generation-batch-count').fill('2');
    await closeStudioOptions(page, { mobileOnly: true });
  }
  await page.locator('#generation-submit').click(); await expect.poll(() => launches.length).toBe(1);
  expect(launches[0].get('collection_id')).toBe(selected ? '12' : null);
});

test('pagehide during open fences the late response and offers explicit draft recovery on return', async ({ page }) => {
  let release, received = false; const gate = new Promise(resolve => { release = resolve; }); let posts = 0;
  await page.route('**/generate/library/collections/context', async route => {
    if (new URLSearchParams(route.request().postData()).get('action') !== 'open') return route.fallback();
    posts++; const response = await route.fetch(); received = true; await gate; await route.fulfill({ response });
  });
  await open(page); await choose(page, '11');
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#positive-prompt').fill('Local text before pagehide');
  await openStudioOptions(page, "saving");
  page.once('dialog', dialog => dialog.accept()); await host(page).locator('[data-collection-open]').click();
  await expect.poll(() => received).toBe(true);
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true })));
  release(); await expect(host(page).locator('[data-collection-status]')).toContainText('Страница была закрыта');
  await expect(page.locator('#positive-prompt')).toHaveValue('Local text before pagehide');
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true })));
  await host(page).locator('[data-collection-refresh]').click();
  await expect(page.locator('#generation-draft-remote')).toBeVisible();
  await expect(page.locator('#positive-prompt')).toHaveValue('Local text before pagehide'); expect(posts).toBe(1);
});

test('access loss after a successful save replaces the old success notice and clears context', async ({ page }) => {
  await open(page); await choose(page);
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#positive-prompt').fill('Private collection context');
  await openStudioOptions(page, "saving");
  await host(page).locator('[data-collection-save]').click(); await expect(host(page).locator('[data-collection-status]')).toContainText('сохранены');
  await page.route('**/generate/library/collections/context?*', route => route.fulfill({ status: 403, json: { error: 'Access revoked' } }));
  await page.evaluate(() => {
    window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }));
    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
  });
  await expect(host(page).locator('[data-collection-status]')).toContainText('Доступ');
  await expect(host(page).locator('[data-collection-record]')).toBeHidden();
  await expect(host(page).locator('[data-collection-save]')).toBeDisabled();
  await expect(page.locator('#positive-prompt')).toHaveValue('Private collection context');
});
