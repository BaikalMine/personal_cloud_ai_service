const { test, expect } = require('@playwright/test');
const fs = require('node:fs');
const path = require('node:path');
const AxeBuilder = require('@axe-core/playwright').default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require('./helpers.cjs');

const open = async (page, route) => { await installPreviewClock(page); await page.goto(route); await settlePage(page); };
const count = page => page.locator('[data-access-count]').first();
const rows = page => page.locator('[data-access-row]');
const componentStyle = fs.readFileSync(path.join(__dirname, 'component-visual-stability.css'), 'utf8');
const frameTop = async page => {
  await page.evaluate(async () => {
    document.activeElement?.blur();
    scrollTo({ top: 0, behavior: 'instant' });
    await new Promise(requestAnimationFrame);
    await new Promise(requestAnimationFrame);
  });
};

for (const theme of ['light', 'dark']) test(`access lists show effective rights and distinct lifetimes in ${theme}`, async ({ page }, info) => {
  await page.emulateMedia({ colorScheme: theme });
  await open(page, '/preview/users');
  await expect(rows(page)).toHaveCount(4);
  const disabled = page.locator('[data-access-row="4"]');
  await expect(disabled).toContainText('Отключён');
  await expect(disabled).toContainText('Нет доступа к генерации');
  await expect(disabled).not.toContainText('Без суточного ограничения');
  const rayka = page.locator('[data-access-row="2"]');
  await expect(rayka).toContainText('Осталось 33 из 50 всего');
  await expect(rayka).toContainText('База видео до 720p');
  await rayka.locator('summary').click();
  await expect(rayka.locator('[data-access-fact="priority"]')).toHaveText('Разрешено');
  await assertNoViewportOverflow(page);
  expect((await new AxeBuilder({ page }).analyze()).violations.filter(v => ['serious','critical'].includes(v.impact))).toEqual([]);
  await frameTop(page);
  await page.screenshot({ path: info.outputPath(`users-${theme}.png`), fullPage: true });
});

for (const theme of ['light', 'dark']) test(`invitation list anchor and rights remain visible in ${theme}`, async ({ page }, info) => {
  await page.emulateMedia({ colorScheme: theme });
  await open(page, '/preview/invites#access-results');
  await expect(rows(page)).toHaveCount(3);
  await expect(page.locator('[data-access-row="47"]')).toContainText('Нет доступа к генерации');
  await expect(page.locator('[data-access-row="46"]')).toContainText('истекло');
  await assertNoViewportOverflow(page);
  await expect(page.getByRole('heading', { name: 'Созданные приглашения' })).toBeInViewport();
  const position = await page.evaluate(() => ({ y: scrollY, heading: document.querySelector('#invite-history-heading').getBoundingClientRect().top, section: document.querySelector('#access-results').getBoundingClientRect().top, margin: getComputedStyle(document.querySelector('#access-results')).scrollMarginTop, padding: getComputedStyle(document.documentElement).scrollPaddingTop, height: innerHeight }));
  expect(position.heading, JSON.stringify(position)).toBeGreaterThanOrEqual(80);
  await page.locator('#access-results').screenshot({ path: info.outputPath(`invites-${theme}.png`), style: componentStyle });
});

test('user filters count and page without losing their URL state', async ({ page }) => {
  await open(page, '/admin/users');
  await expect(count(page)).toHaveText('1–50 из 125');
  const firstIDs = await rows(page).evaluateAll(rows => rows.map(row => row.dataset.accessRow));
  await page.getByRole('link', { name: 'Следующая страница', exact: true }).first().click();
  await expect(count(page)).toHaveText('51–100 из 125');
  const nextIDs = await rows(page).evaluateAll(rows => rows.map(row => row.dataset.accessRow));
  expect(nextIDs.some(id => firstIDs.includes(id))).toBe(false);
  await page.getByRole('link', { name: 'Следующая страница', exact: true }).first().click();
  await expect(count(page)).toHaveText('101–125 из 125');
  await expect(rows(page)).toHaveCount(25);
  await page.getByLabel('Поиск', { exact: true }).fill('member-0');
  await page.locator('.access-list-filter-options > summary').click();
  await page.getByLabel('Действующий доступ').selectOption('video');
  await page.getByLabel('Сортировка').selectOption('name');
  await page.getByRole('button', { name: 'Найти', exact: true }).click();
  await expect(page).not.toHaveURL(/offset=/);
  await expect(page.getByLabel('Действующий доступ')).toHaveValue('video');
  await expect(page.getByLabel('Поиск', { exact: true })).toHaveValue('member-0');
  for (const row of await rows(page).all()) await expect(row.locator('summary')).toContainText('Видео');
  await page.reload();
  await expect(page.getByLabel('Сортировка')).toHaveValue('name');
  await assertNoViewportOverflow(page);
});

test('literal search, expiry and empty state retain a clear reset', async ({ page }) => {
  await open(page, '/admin/users?q=member%25&offset=999');
  await expect(count(page)).toHaveText('0 результатов');
  await expect(rows(page)).toHaveCount(0);
  await page.getByRole('link', { name: 'Сбросить', exact: true }).click();
  await expect(count(page)).toHaveText('1–50 из 125');
  await page.locator('.access-list-filter-options > summary').click();
  await page.getByLabel('Состояние').selectOption('expired');
  await page.getByRole('button', { name: 'Найти', exact: true }).click();
  for (const row of await rows(page).all()) await expect(row).toContainText('Срок истёк');
  await expect(rows(page)).not.toHaveCount(0);
  await page.getByRole('link', { name: 'Сбросить', exact: true }).click();
  await page.locator('.access-list-filter-options > summary').click();
  await page.getByLabel('Аккаунт истекает в течение 7 дней').check();
  await page.getByRole('button', { name: 'Найти', exact: true }).click();
  await expect(page).toHaveURL(/soon=1/);
  for (const row of await rows(page).all()) await expect(row).toContainText('Временный аккаунт');
});

test('invitation pages beyond 200 use exact IDs and preserve filters in actions', async ({ page }) => {
  await open(page, '/admin/invites?offset=200#access-results');
  await expect(count(page)).toHaveText('201–225 из 225');
  await expect(rows(page)).toHaveCount(25);
  const row = rows(page).first();
  const id = await row.getAttribute('data-access-row');
  expect(BigInt(id)).toBeGreaterThan(9007199254740991n);
  const action = await row.locator('form').last().getAttribute('action');
  expect(action).toBe(`/admin/invites/${id}/delete?offset=200`);
  await page.getByLabel('Поиск', { exact: true }).fill(id);
  await page.getByRole('button', { name: 'Найти', exact: true }).click();
  await expect(count(page)).toHaveText('1–1 из 1');
  await expect(rows(page)).toHaveAttribute('data-access-row', id);
  let mutations = 0;
  await page.route('**/admin/invites/*/delete*', async route => { mutations++; await route.fulfill({status:403,body:'Preview action rejected'}); });
  page.once('dialog', dialog => dialog.dismiss());
  await page.getByRole('button', { name: `Удалить приглашение ${id}`, exact: true }).click();
  expect(mutations).toBe(0);
  await assertNoViewportOverflow(page);
});

test('native list filters and pagination work without JavaScript', async ({ browser }, info) => {
  const context = await browser.newContext({ javaScriptEnabled: false, reducedMotion: 'reduce', viewport: info.project.use.viewport, baseURL: info.project.use.baseURL || process.env.UI_PREVIEW_URL });
  const page = await context.newPage();
  await page.goto('/admin/users?sort=name');
  await expect(count(page)).toHaveText('1–50 из 125');
  await expect(page.getByRole('link', { name: 'Следующая страница', exact: true }).first()).toContainText('→');
  await page.getByRole('link', { name: 'Следующая страница', exact: true }).first().click();
  await expect(count(page)).toHaveText('51–100 из 125');
  await expect(page.getByLabel('Сортировка')).toHaveValue('name');
  await page.getByLabel('Поиск', { exact: true }).fill('member-125');
  await page.getByRole('button', { name: 'Найти', exact: true }).click();
  await expect(count(page)).toHaveText('1–1 из 1');
  await expect(rows(page).locator('.user-link')).toHaveAttribute('href', '/admin/users/9007199254741125');
  await context.close();
});

test('320px list filters, row details and controls remain reachable', async ({ page }, info) => {
  test.skip(info.project.name !== 'mobile-390', 'one narrow-width check');
  await page.setViewportSize({ width: 320, height: 740 });
  await open(page, '/admin/users?q=member-001');
  await rows(page).locator('summary').click();
  await assertNoViewportOverflow(page);
  for (const control of await page.locator('.access-list input,.access-list select,.access-list button,.access-list a.button').all()) {
    if (!(await control.isVisible()) || (await control.getAttribute('type')) === 'checkbox') continue;
    const box = await control.boundingBox();
    expect(box.width).toBeGreaterThanOrEqual(44); expect(box.height).toBeGreaterThanOrEqual(44);
  }
  await frameTop(page);
  await page.screenshot({path:info.outputPath('users-320.png'),fullPage:true});
});

test('320px invitation list anchor and actions remain reachable', async ({ page }, info) => {
  test.skip(info.project.name !== 'mobile-390', 'one narrow-width check');
  await page.setViewportSize({ width: 320, height: 740 });
  await open(page, '/admin/invites?q=9007199254742001#access-results');
  await assertNoViewportOverflow(page);
  await expect(page.getByRole('heading', { name: 'Созданные приглашения' })).toBeInViewport();
  expect(await page.locator('#invite-history-heading').evaluate(el => el.getBoundingClientRect().top)).toBeGreaterThanOrEqual(80);
  await page.locator('#access-results').screenshot({path:info.outputPath('invites-320.png'),style:componentStyle});
});
