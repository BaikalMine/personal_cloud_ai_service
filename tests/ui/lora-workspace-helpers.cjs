const { expect } = require('@playwright/test');
const inline = page => page.locator('[data-caption-inline]');
const stage = async (page, value) => {
  if (await page.locator('[data-lora-training-page]').getAttribute('data-training-stage') !== value) {
    await page.locator(`[data-training-step="${value}"]`).click();
  }
};
const captionAt = async (page, index = 0) => {
  await stage(page, 'captions');
  const cards = page.locator('.lora-dataset-item');
  if (index < 0) index = await cards.count() + index;
  if (page.viewportSize().width < 760) {
    await inline(page).locator('[data-caption-strip] button').nth(index).click();
  } else {
    await cards.nth(index).locator('[data-caption-open]').click();
  }
  await expect(inline(page).locator('[data-caption-title]')).toHaveText(`Кадр ${index + 1} из ${await cards.count()}`);
  return inline(page).locator('[data-caption-text]');
};
const frameAction = async (page, index, action) => {
  await captionAt(page, index);
  if (page.viewportSize().width < 760) return inline(page).locator(`[data-caption-${action}]`);
  const card = page.locator('.lora-dataset-item').nth(index);
  if (action === 'include') return card.getByRole('checkbox');
  if (action === 'reference') return card.locator('[data-dataset-reference]');
  if (action === 'describe') return card.locator('[data-lora-caption-one]');
  const names = { 'move-up': 'Переместить выше', 'move-down': 'Переместить ниже', remove: 'Убрать изображение' };
  return card.getByRole('button', { name: names[action], exact: true });
};
module.exports = { inline, stage, captionAt, frameAction };
