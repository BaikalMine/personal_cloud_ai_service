const { test, expect } = require('@playwright/test');
const { settlePage, openStudioOptions } = require('./helpers.cjs');

test('batch count can be erased and typed again without minimum substitution', async ({ page }) => {
  await page.goto('/preview/generate');
  await settlePage(page);
  await openStudioOptions(page, "series");
  await page.locator('#generation-batch-enabled').check();
  const count = page.locator('#generation-batch-count');
  const submit = page.locator('#generation-submit');
  for (const replacement of ['6', '5', '20']) {
    await count.fill('4');
    await count.press('Backspace');
    await expect(count).toHaveValue('');
    await expect(submit).toBeDisabled();
    await count.pressSequentially(replacement);
    await expect(count).toHaveValue(replacement);
    if (replacement === '20') {
      await expect(submit).toBeDisabled();
      await expect(page.locator('#generation-batch-error')).toContainText('Доступно запусков');
    } else {
      await expect(submit).toBeEnabled();
    }
    await expect(submit).toContainText(replacement);
  }
  await count.fill('');
  await count.blur();
  await expect(count).toHaveValue('');
  await expect(submit).toBeDisabled();
  await expect(page.locator('#generation-batch-error')).toContainText('от 2 до 20');
  await count.fill('21');
  await expect(count).toHaveValue('21');
  await expect(submit).toBeDisabled();
  await count.fill('2');
  await expect(submit).toBeEnabled();
});
