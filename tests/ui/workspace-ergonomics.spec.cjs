const { test, expect } = require('@playwright/test');
const { settlePage, chooseWorkflow, assertNoViewportOverflow } = require('./helpers.cjs');

test('find an available parameter from a closed studio and return to it', async ({ page }) => {
  await page.goto('/generate?draft=none');
  await settlePage(page);
  await page.locator('.workspace-find-open').click();
  const search = page.locator('.workspace-finder input');
  await search.fill('Skin Master');
  await expect(page.locator('.workspace-finder [role=status]')).toBeVisible();
  await search.fill('CFG');
  await search.press('Enter');
  await expect(page.locator('#generation-cfg')).toBeFocused();
  await page.locator('#studio-settings [data-workspace-find]').click();
  await search.fill('размер');
  await search.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(page.locator('#studio-settings-size')).toBeVisible();
});

test('effects switch independently of the editor and remain set between groups', async ({ page }) => {
  await page.goto('/generate?draft=none');
  await settlePage(page);
  await chooseWorkflow(page, 'krea2-pro');
  await page.locator('[data-dock-settings]').click();
  const panel = page.locator('#studio-settings-processing');
  await expect(panel).toBeVisible();
  for (const id of ['4013', '4014']) await panel.locator('[data-krea-pro-toggle="' + id + '"]').check();
  await expect(panel.locator('.krea-pro-field-grid:visible')).toHaveCount(0);
  await panel.getByRole('button', { name: 'Лицо', exact: true }).click();
  await expect(panel.locator('.krea-pro-field-grid:visible')).toHaveCount(1);
  await page.locator('#studio-settings [data-workspace-find]').click();
  await page.locator('.workspace-finder input').fill('Skin Master');
  await page.locator('.workspace-find-results button').first().click();
  await panel.locator('[data-krea-pro-toggle="4096"]').check();
  await panel.locator('[data-effects-active]').click();
  await expect(panel.locator('.effect:visible')).toHaveCount(3);
  await expect(panel.locator('[data-effects-active] b')).toHaveText('3');
  await page.locator('#studio-settings-close').click();
  await expect(page.locator('[data-effects-count]')).toHaveText('3');
  const settings = await page.locator('[name=krea_pro_settings]').evaluate(input => new FormData(input.form).get(input.name));
  expect(JSON.parse(settings).enabled).toMatchObject({ 4013: true, 4014: true, 4096: true });
  await assertNoViewportOverflow(page, 'Launch dock with effects');
});

test('model preview opens the model, with removal outside the open button', async ({ page }) => {
  await page.goto('/preview/model-library');
  await settlePage(page);
  const card = page.locator('.model-card').first();
  await expect(card).toBeVisible();
  const open = await card.locator('button').first().boundingBox();
  const remove = await card.locator('.model-card-delete').boundingBox();
  expect(open.x + open.width).toBeLessThanOrEqual(remove.x + 1);
  const cover = await card.locator('.model-cover').boundingBox();
  await page.mouse.click(cover.x + cover.width / 2, cover.y + cover.height / 2);
  await expect(page.locator('dialog[open]')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(card.locator('button').first()).toBeFocused();
});

test('gallery preserves selection and view, actions fit even at 320px', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto('/preview/gallery');
  await settlePage(page);
  await page.locator('[data-gallery-select]').first().check();
  await page.locator('[data-gallery-layout=list]').click();
  await expect(page.locator('[data-gallery-selection-count]')).toHaveText('1');
  await page.reload();
  await expect(page.locator('[data-gallery-layout=list]')).toHaveAttribute('aria-pressed', 'true');
  await page.locator('[data-gallery-flag=favorite]').click();
  await expect(page.locator('[data-gallery-visible-count]')).toHaveText('2');
  const menu = page.locator('[data-gallery-item]:visible .gallery-card-menu').first();
  await menu.locator('summary').click();
  await expect(menu.locator('dialog')).toBeVisible();
  expect(await menu.locator('dialog').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await page.keyboard.press('Escape');
  await expect(menu.locator('summary')).toBeFocused();
  await assertNoViewportOverflow(page, 'Compact gallery');
});
