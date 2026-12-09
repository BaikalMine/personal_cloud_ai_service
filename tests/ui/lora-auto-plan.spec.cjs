const { test, expect } = require('@playwright/test');
const { settlePage } = require('./helpers.cjs');

test('automatic verification control remains unavailable by default', async ({ page }) => {
  await page.goto('/preview/lora-training?new=1');
  await settlePage(page);
  await page.locator('[data-training-step="training"]').click();
  const control = page.locator('.lora-resolution-control').filter({
    has: page.locator('[data-auto-plan-enabled]'),
  });
  await expect(control.getByText('Автопроверка недоступна')).toBeVisible();
  await expect(control.locator('[data-auto-plan-enabled]')).toBeDisabled();
  await expect(control.locator('[data-auto-plan-limit]')).toBeDisabled();
  await expect(control.locator('[data-auto-plan-limit]')).toHaveValue('60');
  await expect(control).toContainText('Общий лимит может оставить часть моделей без проверки');
});
