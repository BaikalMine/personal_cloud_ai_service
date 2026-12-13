const { test, expect } = require('@playwright/test');
const AxeBuilder = require('@axe-core/playwright').default;
const { settlePage, assertNoViewportOverflow } = require('./helpers.cjs');
const viewer = page => page.locator('#gallery-lightbox');
const card = (page, id) => page.locator('[data-gallery-item]').filter({ has: page.locator(`[data-media-id="${id}"]`) });
const facts = async page => {
  const tab = viewer(page).locator('[data-viewer-tab="facts"]');
  if (await tab.isVisible()) await tab.click();
};
const open = async (page, id) => {
  await page.goto('/preview/gallery-postprocess'); await settlePage(page);
  await card(page, id).locator('[data-gallery-open]').click();
  await expect(viewer(page)).toBeVisible();
};
test.beforeEach(async ({ page }) => page.on('pageerror', error => { throw error; }));

for (const theme of ['light', 'dark']) test(`postprocess image keeps requested and measured facts distinct in ${theme}`, async ({ page }, info) => {
  await page.addInitScript(value => localStorage.setItem('ai_gateway_theme', value), theme);
  await open(page, '601');
  await expect.poll(() => viewer(page).locator('img').evaluate(image => image.complete && image.naturalWidth > 0)).toBe(true);
  await page.screenshot({ path: info.outputPath(`image-${theme}.png`) });
  await facts(page);
  await expect(viewer(page).locator('[data-inspector-measurement-status]')).toContainText('Размер результата отличается от заданного');
  await expect(viewer(page).locator('[data-inspector-parameters]')).toContainText('2560 × 1664');
  await expect(viewer(page).locator('[data-inspector-parameters]')).not.toContainText(/seed|sampler/i);
  await expect(viewer(page).locator('[data-inspector-prompt]')).toBeHidden();
  await expect(viewer(page).locator('[data-gallery-lightbox-repeat]')).toBeHidden();
  await expect(viewer(page).getByRole('link', { name: 'Исходный файл', exact: true })).toHaveAttribute('href', '/gallery?media=1');
  await assertNoViewportOverflow(page, `postprocess ${theme}`);
  expect((await new AxeBuilder({ page }).include('#gallery-lightbox').analyze()).violations).toEqual([]);
  await page.screenshot({ path: info.outputPath(`facts-${theme}.png`) });
  await page.keyboard.press('Escape');
  await expect(card(page, '601').locator('[data-gallery-open]')).toBeFocused();
  await card(page, '601').locator('.gallery-card-menu summary').click();
  await expect(card(page, '601').locator('[data-gallery-repeat], a[href*="variant="]')).toHaveCount(0);
  await expect(card(page, '1')).toContainText('284797972294826');
});

test('postprocess video retains rational target FPS and shows measured disagreement', async ({ page }, info) => {
  await open(page, '602');
  await expect.poll(() => viewer(page).locator('video').evaluate(video => video.readyState >= 2)).toBe(true);
  await facts(page);
  await expect(viewer(page).locator('[data-inspector-parameters]')).toContainText('60000/1001');
  await expect(viewer(page).locator('[data-inspector-measurement-status]')).toContainText('Средняя частота кадров отличается');
  await assertNoViewportOverflow(page, 'postprocess video');
  await page.screenshot({ path: info.outputPath('video-facts.png') });
});

test('retained plan survives without an execution snapshot and keeps exact large source ID', async ({ page }) => {
  await open(page, '603'); await facts(page);
  await expect(viewer(page).locator('[data-inspector-status]')).toContainText('не сохранён');
  await expect(viewer(page)).toContainText('доступность не проверена');
  await expect(viewer(page).getByRole('link', { name: 'Исходный файл', exact: true })).toHaveCount(0);
  await viewer(page).locator('[data-inspector-technical] summary').click();
  await expect(viewer(page).locator('[data-inspector-evidence]')).toContainText('Снимок исполнения больше недоступен');
  const raw = await viewer(page).locator('[data-inspector-download-passport]').evaluate(async link => (await fetch(link.href)).text());
  expect(JSON.parse(raw).evidence_state).toBe('retained_plan_only');
  expect(JSON.parse(raw).postprocess.sources[0].media_id).toBe('9007199254740993');
  expect(raw).not.toMatch(/"seed"|"sampler"/);
});

test('unavailable postprocess source has no active file link', async ({ page }) => {
  await page.route('**/generate/jobs/passport?job=postprocess-preview-image', async route => {
    const response = await route.fetch(), data = await response.json();
    data.postprocess.sources[0].availability = 'unavailable';
    await route.fulfill({ response, json: data });
  });
  await open(page, '601'); await facts(page);
  await expect(viewer(page)).toContainText('Исходный файл больше недоступен');
  await expect(viewer(page).getByRole('link', { name: 'Исходный файл', exact: true })).toHaveCount(0);
});

test('postprocess task and studio history do not offer sampler edits or execution', async ({ page }, info) => {
  const fixture = await (await page.request.get('/preview/postprocess/data')).json();
  const posts = [];
  page.on('request', request => { if (request.method() === 'POST' && /\/generate\/(run|jobs\/(retry|repeat|postprocess))/.test(request.url())) posts.push(request.url()); });
  await page.route(/\/api\/tasks(?:\?|$)/, route => route.fulfill({ json: { schema_version: 1, tasks: [fixture.task], total: 1, revision: 1, next_cursor: '', access: { generation: true } } }));
  await page.route('**/api/tasks/detail?*', route => route.fulfill({ json: fixture.detail }));
  await page.goto('/preview/tasks?task=generation:postprocess-preview-image'); await settlePage(page);
  await expect(page.locator('[data-task-detail-title]')).toHaveText('Постобработка изображения');
  await expect(page.locator('[data-task-detail-body]')).toContainText('2560 × 1664');
  await expect(page.locator('[data-task-detail-body]')).not.toContainText(/seed|sampler/i);
  await expect(page.locator('[data-task-actions] a[href*="edit_job"]')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Исходный файл', exact: true })).toHaveAttribute('href', '/gallery?media=1');
  await assertNoViewportOverflow(page, 'postprocess task');
  await page.screenshot({ path: info.outputPath('task.png') });
  await page.getByRole('link', { name: 'Исходный файл', exact: true }).scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath('task-plan.png') });
  await page.route(/\/generate\/jobs$/, route => route.fulfill({ json: { jobs: [fixture.job], revision: 1 } }));
  await page.route('**/generate/jobs/detail?*', route => route.fulfill({ json: { job: fixture.job, transitions: [] } }));
  await page.route('**/generate/variants', route => route.fulfill({ json: { variants: [fixture.variant] } }));
  await page.route('**/generate/jobs/events?*', route => route.fulfill({ contentType: 'text/event-stream', body: ': fixture\n\n' }));
  await page.goto('/preview/generate?job=postprocess-preview-image&variant=601'); await settlePage(page);
  await expect(page.locator('#generation-repeat-notice')).toContainText('Параметры генерации не изменены');
  const job = page.locator('.generation-job[data-job-id="postprocess-preview-image"]');
  if (!(await job.isVisible())) await page.locator('[data-studio-tab="result"]').click();
  await expect(job).toBeVisible();
  await expect(job).toContainText('Постобработка изображения');
  await expect(job).toContainText('План: 2560 × 1664');
  await expect(job).not.toContainText(/seed|Промт пока не сохранён/i);
  await expect(job.getByRole('button', { name: /повтор/i })).toHaveCount(0);
  await job.scrollIntoViewIfNeeded();
  await assertNoViewportOverflow(page, 'postprocess history');
  await page.screenshot({ path: info.outputPath('history.png') });
  expect(posts).toEqual([]);
});

test('late postprocess variant never replaces a manually edited prompt', async ({ page }) => {
  const fixture = await (await page.request.get('/preview/postprocess/data')).json();
  let release, entered;
  const gate = new Promise(resolve => { release = resolve; });
  const received = new Promise(resolve => { entered = resolve; });
  await page.route('**/generate/variants', async route => {
    entered(); await gate;
    await route.fulfill({ json: { variants: [fixture.variant] } });
  });
  try {
    await page.goto('/preview/generate?variant=601'); await received;
    const prompt = page.locator('#positive-prompt');
    await prompt.fill('Manually edited draft, keep this exact prompt.');
    release();
    await expect(page.locator('#generation-repeat-notice')).toContainText('Параметры генерации не изменены');
    await expect(prompt).toHaveValue('Manually edited draft, keep this exact prompt.');
    await expect(page).not.toHaveURL(/variant=/);
  } finally { release(); }
});

test('postprocess facts remain reachable at 320px', async ({ page }, info) => {
  test.skip(info.project.name !== 'mobile-390');
  await page.setViewportSize({ width: 320, height: 740 });
  await open(page, '602'); await facts(page);
  await expect(viewer(page).locator('[data-inspector-parameters]')).toContainText('60000/1001');
  await assertNoViewportOverflow(page, 'postprocess 320');
  await page.screenshot({ path: info.outputPath('facts-320.png') });
});
