const { test, expect } = require('@playwright/test');
const { randomInt } = require('node:crypto');
const AxeBuilder = require('@axe-core/playwright').default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require('./helpers.cjs');

const fresh = () => '/admin/users/' + randomInt(10000, 900000000);
const form = page => page.locator('[data-admin-user-access-form]');
const input = (page, name) => form(page).locator(`[name="${name}"]`);
const tabs = page => page.getByRole('navigation', { name: 'Разделы профиля', exact: true });
const open = async (page, route = '/preview/user') => { await installPreviewClock(page); await page.goto(route); await settlePage(page); };
const save = async page => { await form(page).getByRole('button', { name: 'Сохранить права', exact: true }).click(); await settlePage(page); };

for (const theme of ['light', 'dark']) test(`profile access uses shared limits and real quota balance in ${theme}`, async ({ page }, info) => {
  const errors = []; page.on('pageerror', error => errors.push(error.message));
  await page.emulateMedia({ colorScheme: theme }); await open(page);
  await expect(tabs(page).locator('[aria-current=page]')).toHaveText('Доступ и лимиты');
  await expect(form(page).locator('[data-access-fact=photo]')).toHaveText('12 в сутки; 50 всего');
  await expect(form(page).locator('[data-access-fact=video]')).toHaveText('2 в сутки; 8 всего');
  await page.getByText('Остаток квот', { exact: true }).click();
  await expect(page.locator('.profile-current-quotas')).toContainText('Осталось 9 из 12 сегодня');
  await expect(page.locator('.profile-current-quotas')).toContainText('Осталось 33 из 50 всего');
  await assertNoViewportOverflow(page, 'profile access');
  const axe = await new AxeBuilder({ page }).include('main').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
  expect(axe.violations).toEqual([]); expect(errors).toEqual([]);
  await page.screenshot({ path: info.outputPath(`profile-access-${theme}.png`), fullPage: true });
});

test('tabs are real routes with isolated contents and native history', async ({ page }, info) => {
  await open(page);
  for (const [name, tab, heading] of [['Задачи','tasks','Задачи пользователя'], ['Активность','activity','Активность'], ['Сессии','sessions','Активные сессии']]) {
    await tabs(page).getByRole('link', { name, exact: true }).click(); await settlePage(page);
    await expect(page).toHaveURL(new RegExp(`tab=${tab}`)); await expect(tabs(page).locator('[aria-current=page]')).toHaveText(name);
    await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible(); await expect(form(page)).toHaveCount(0);
    await assertNoViewportOverflow(page, tab);
    const axe = await new AxeBuilder({ page }).include('main').withTags(['wcag2a','wcag2aa','wcag21aa']).analyze(); expect(axe.violations).toEqual([]);
    await page.screenshot({ path: info.outputPath(`profile-${tab}.png`), fullPage: true });
  }
  await page.goBack(); await expect(tabs(page).locator('[aria-current=page]')).toHaveText('Активность');
});

test('editing separate quotas persists with a new effective summary', async ({ page }) => {
  const route = fresh(); await open(page, route);
  await input(page, 'image_generation_daily_limit').fill('17');
  await input(page, 'video_generation_daily_unlimited').check();
  await input(page, 'max_video_generation_quality').selectOption('1080');
  await expect(input(page, 'video_generation_daily_limit')).toBeDisabled();
  await expect(form(page).locator('[data-access-fact=photo]')).toHaveText('17 в сутки; 50 всего');
  await expect(form(page).locator('[data-access-fact=video]')).toHaveText('без ограничения в сутки; 8 всего');
  await expect(form(page).locator('[data-user-access-status]')).toContainText('ещё не сохранены');
  await save(page); await expect(page.locator('main [role=status]').first()).toContainText('Права доступа обновлены');
  await expect(input(page, 'image_generation_daily_limit')).toHaveValue('17');
  await expect(input(page, 'video_generation_daily_unlimited')).toBeChecked();
  await page.reload(); await settlePage(page); await expect(input(page, 'max_video_generation_quality')).toHaveValue('1080');
});

test('training-only access normalizes queue and mining flags without granting generation', async ({ page }) => {
  await open(page, fresh());
  await input(page, 'can_train_image_lora').check(); await input(page, 'can_use_quick_generation').uncheck();
  await expect(input(page, 'queue_priority')).toBeEnabled(); await input(page, 'queue_priority').check();
  await expect(form(page).locator('[data-access-fact=photo]')).toHaveText('Нет доступа');
  await expect(form(page).locator('[data-access-fact=training]')).toHaveText('Разрешено');
  await expect(form(page).locator('[data-access-fact=mining]')).toHaveText('Нет доступа');
  await save(page); await expect(input(page, 'can_use_quick_generation')).not.toBeChecked();
  await expect(input(page, 'can_train_image_lora')).toBeChecked(); await expect(input(page, 'queue_priority')).toBeChecked();
  await expect(input(page, 'pause_mining_for_quick_generation')).not.toBeChecked();
});

test('rejected save keeps entered fields and permits correction', async ({ page }) => {
  await open(page, fresh()); await input(page, 'can_train_image_lora').check();
  await input(page, 'image_generation_daily_limit').fill('-4');
  await form(page).evaluate(form => { form.noValidate = true; });
  await save(page); await expect(page.locator('main [role=alert]')).toContainText('Изменения не сохранены');
  await expect(input(page, 'image_generation_daily_limit')).toHaveValue('-4'); await expect(input(page, 'can_train_image_lora')).toBeChecked();
  await input(page, 'image_generation_daily_limit').fill('23'); await save(page);
  await expect(input(page, 'image_generation_daily_limit')).toHaveValue('23'); await expect(page.locator('main [role=alert]')).toHaveCount(0);
});

test('session pagination preserves filters and revokes only the selected row', async ({ page }) => {
  const route = fresh(); await open(page, route + '?tab=sessions');
  const rows = () => page.locator('[data-profile-session]');
  await expect(rows()).toHaveCount(50); await expect(page.locator('[data-access-count]')).toHaveText('1–50 из 125');
  const ids = await rows().evaluateAll(rows => rows.map(row => row.dataset.profileSession));
  await page.getByRole('link', { name: 'Следующая страница', exact: true }).click();
  await expect(page.locator('[data-access-count]')).toHaveText('51–100 из 125');
  const later = await rows().evaluateAll(rows => rows.map(row => row.dataset.profileSession)); expect(later.some(id => ids.includes(id))).toBe(false);
  const target = await rows().first().getAttribute('data-profile-session');
  await rows().first().getByRole('button', { name: /Завершить сессию/ }).click();
  await page.getByRole('dialog', { name: 'Подтвердите действие' }).getByRole('button', { name: 'Подтвердить', exact: true }).click();
  await page.waitForURL(url => url.searchParams.get('security') === 'session_revoked');
  await settlePage(page);
  await expect(page).toHaveURL(/offset=50/); await expect(page.locator(`[data-profile-session="${target}"]`)).toHaveCount(0);
  await expect(page.locator('[data-access-count]')).toHaveText('51–100 из 124');
  await page.getByLabel('Поиск устройства или адреса').fill('%_test');
  await page.getByRole('button', { name: 'Применить фильтры', exact: true }).click(); await settlePage(page);
  await expect(rows()).toHaveCount(25); await expect(page).not.toHaveURL(/offset=/); await assertNoViewportOverflow(page, 'filtered sessions');
});

test('tasks and activity support bounded pages and empty filters', async ({ page }) => {
  const route = fresh(); await open(page, route + '?tab=tasks');
  await expect(page.locator('[data-profile-task]')).toHaveCount(50);
  const ids = await page.locator('[data-profile-task]').evaluateAll(rows => rows.map(row => row.dataset.profileTask));
  await page.getByRole('link', { name: 'Более ранние', exact: true }).click(); await settlePage(page);
  await expect(page).toHaveURL(/cursor=/);
  const later = await page.locator('[data-profile-task]').evaluateAll(rows => rows.map(row => row.dataset.profileTask)); expect(later.some(id => ids.includes(id))).toBe(false);
  await page.getByLabel('Тип задачи').selectOption('lora_training'); await page.getByRole('button', { name: 'Найти', exact: true }).click();
  await expect(page.locator('[data-profile-task]')).toHaveCount(31); await expect(page).not.toHaveURL(/cursor=/);
  await tabs(page).getByRole('link', { name: 'Активность', exact: true }).click();
  await expect(page.locator('[data-access-count]')).toHaveText('1–50 из 125');
  await page.getByRole('combobox', { name: 'Результат', exact: true }).selectOption('error'); await page.getByRole('button', { name: 'Найти', exact: true }).click();
  await expect(page.locator('[data-access-count]')).toHaveText('1–25 из 25');
  await page.getByLabel('Поиск по адресу запроса').fill('missing-query'); await page.getByRole('button', { name: 'Найти', exact: true }).click();
  await expect(page.locator('[data-access-count]')).toHaveText('0 результатов'); await expect(page.locator('main')).toContainText('Запросов с такими условиями нет.');
});

test('administrator and disabled profiles do not present misleading effective access', async ({ page }) => {
  await open(page, '/admin/users/1'); await expect(form(page)).toHaveCount(0); await expect(page.locator('main')).toContainText('Администратору доступны все сервисы');
  await tabs(page).getByRole('link', { name: 'Сессии', exact: true }).click();
  const current = page.locator('[data-profile-session="1"]'); await expect(current).toContainText('Текущая сессия'); await expect(current.getByRole('button')).toHaveCount(0);
  await expect(page.locator('[name=confirm_username]')).toHaveCount(0);
  await open(page, '/admin/users/4'); await expect(page.locator('.profile-effective-access')).toContainText('Нет доступа'); await expect(page.locator('.profile-current-quotas')).toHaveCount(0);
  await assertNoViewportOverflow(page, 'disabled long username');
  await expect(page.locator('.workspace-account-toggle')).toBeInViewport({ ratio: 1 });
  await open(page, '/admin/users/5'); await expect(page.locator('.profile-effective-access')).toContainText('Нет доступа'); await expect(page.locator('main')).toContainText('Срок аккаунта истёк');
});

test('saved workflow restrictions survive an unavailable model catalog', async ({ page }, info) => {
  const checkPolicy = async () => {
    const policy = page.locator('.generation-policy-form');
    for (const name of ['preset_id', 'model_id', 'krea_lora_group']) {
      await expect(policy.locator(`[name="${name}"]`)).toBeChecked();
    }
    const legacy = policy.locator('[name="flux_lora_group"]');
    await expect(legacy).toHaveAttribute('type', 'hidden');
    await expect(legacy).toHaveValue('saved-flux-group');
  };
  await open(page, '/admin/users/7'); await page.locator('.profile-policy > summary').click();
  await checkPolicy();
  await page.getByRole('button', { name: 'Сохранить правила генерации', exact: true }).click(); await settlePage(page);
  await expect(page.locator('.profile-policy')).toHaveAttribute('open', '');
  await checkPolicy();
  await assertNoViewportOverflow(page, 'saved unavailable policy');
  await page.locator('.profile-policy').screenshot({ path: info.outputPath('profile-policy.png') });
});

test('native pointer controls work when application scripts cannot load', async ({ page }) => {
  await page.route('**/static/**', route => new URL(route.request().url()).pathname.endsWith('.js') ? route.abort('failed') : route.continue());
  await open(page, fresh()); await expect(form(page).locator('[data-user-access-review]')).toBeVisible();
  await input(page, 'image_generation_daily_limit').fill('21');
  await form(page).getByRole('button', { name: 'Проверить изменения', exact: true }).click();
  await expect(form(page).locator('[data-access-fact=photo]')).toHaveText('21 в сутки; 50 всего');
  await form(page).getByRole('button', { name: 'Сохранить права', exact: true }).click(); await expect(page).toHaveURL(/access=changed/);
});

test('native tabs and server review work without JavaScript', async ({ browser, baseURL }, info) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false, reducedMotion: 'reduce', viewport: info.project.use.viewport });
  try {
    const page = await context.newPage(); await page.goto(fresh());
    const activate = async locator => { await locator.focus(); await locator.press('Enter'); };
    await input(page, 'image_generation_daily_limit').fill('19');
    await activate(form(page).getByRole('button', { name: 'Проверить изменения', exact: true }));
    await expect(form(page).locator('[data-access-fact=photo]')).toHaveText('19 в сутки; 50 всего');
    await expect(form(page).locator('[data-user-access-status]')).toContainText('ещё не сохранены');
    await activate(form(page).getByRole('button', { name: 'Сохранить права', exact: true }));
    await expect(page).toHaveURL(/access=changed/);
    await expect(input(page, 'image_generation_daily_limit')).toHaveValue('19');
    await activate(tabs(page).getByRole('link', { name: 'Сессии', exact: true }));
    await expect(page.locator('[data-profile-session]')).toHaveCount(50);
    await activate(page.getByRole('link', { name: 'Следующая страница', exact: true }));
    await expect(page.locator('[data-access-count]')).toHaveText('51–100 из 125');
  } finally { await context.close(); }
});

test('320px profile keeps controls, row details and save action reachable', async ({ page }, info) => {
  test.skip(info.project.name !== 'mobile-390', 'single narrow-width acceptance');
  await page.setViewportSize({ width: 320, height: 640 }); await open(page, fresh());
  await input(page, 'can_train_image_lora').check(); await input(page, 'can_use_quick_generation').uncheck();
  await assertNoViewportOverflow(page, '320px access'); await save(page);
  await form(page).getByRole('button', { name: 'Сохранить права', exact: true }).scrollIntoViewIfNeeded();
  await expect(form(page).getByRole('button', { name: 'Сохранить права', exact: true })).toBeInViewport();
  await page.screenshot({ path: info.outputPath('profile-save-320.png') });
  await tabs(page).getByRole('link', { name: 'Сессии', exact: true }).click();
  await page.locator('[data-profile-session]').first().locator('summary').click(); await assertNoViewportOverflow(page, '320px sessions');
  await page.locator('[data-profile-session]').first().screenshot({ path: info.outputPath('profile-session-320.png') });
});
