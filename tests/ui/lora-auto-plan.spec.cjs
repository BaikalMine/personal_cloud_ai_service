const { test, expect } = require('@playwright/test');
const fs = require('node:fs');
const path = require('node:path');

test('automatic verification control remains unavailable', async ({ page }) => {
  const template = fs.readFileSync(path.join(__dirname, '../../internal/gateway/templates/lora_training.html'), 'utf8');
  const section = template.match(/<div class="lora-resolution-control">\s*<span><b>Автопроверка недоступна<\/b>[\s\S]*?<\/div>/);
  expect(section).not.toBeNull();
  await page.setContent(section[0]);
  await expect(page.locator('[data-auto-plan-enabled]')).toBeDisabled();
  await expect(page.locator('[data-auto-plan-limit]')).toBeDisabled();
  await expect(page.locator('[data-auto-plan-limit]')).toHaveValue('60');
  await expect(page.locator('body')).toContainText('Общий лимит может оставить часть моделей без проверки');
});
