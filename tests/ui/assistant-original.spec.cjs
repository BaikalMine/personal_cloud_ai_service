const { test, expect } = require('@playwright/test');
const { settlePage, assertNoViewportOverflow, openStudioOptions } = require('./helpers.cjs');
const original = 'A ceramic vase on a table, soft daylight.';
async function apply(page) {
  page.on('dialog', dialog => dialog.type() === 'beforeunload' ? dialog.accept() : dialog.dismiss());
  await page.goto('/preview/generate'); await settlePage(page);
  await page.locator('#positive-prompt').fill(original);
  await page.locator('#prompt-assistant-open').click();
  await page.locator('#prompt-assistant-improve').click();
  await expect(page.locator('#prompt-assistant-apply')).toBeEnabled();
  const proposal = await page.locator('#prompt-assistant-draft').inputValue();
  await page.locator('#prompt-assistant-apply').click();
  await expect(page.locator('#prompt-assistant')).toBeHidden();
  await expect(page.locator('#positive-prompt')).toHaveValue(proposal);
  return proposal;
}

test('original is reachable after apply and draft reload without opening the keyboard', async ({ page }, info) => {
  const proposal = await apply(page);
  const restore = page.getByRole('button', { name: 'Вернуть мой текст', exact: true });
  await expect(restore).toBeVisible();
  await restore.scrollIntoViewIfNeeded();
  await assertNoViewportOverflow(page, 'restore original prompt');
  await page.screenshot({ path: info.outputPath('restore-original-available.png') });
  await openStudioOptions(page, "saving");
  await page.locator('#generation-draft-save').click();
  await expect(page.locator('#generation-draft-status')).toHaveText('Сохранено');
  await page.goto('/preview/generate'); await settlePage(page);
  await expect(restore).toBeVisible();
  await restore.click();
  await expect(page.locator('#positive-prompt')).toHaveValue(original);
  await expect(page.locator('#positive-prompt')).not.toBeFocused();
  await expect(page.locator('#prompt-assistant-launch-state')).toHaveText('Исходный текст возвращён');
  await expect(restore).toBeHidden();
  await page.locator('#positive-prompt').fill(original + ' With a blue ribbon.');
  await expect(page.locator('#positive-prompt')).toHaveValue(original + ' With a blue ribbon.');
  await page.locator('#prompt-assistant-open').click();
  await expect(page.locator('#prompt-assistant-draft')).toHaveValue(proposal);
});

test('manual edits require confirmation and blur save cannot swallow the restore click', async ({ page }) => {
  await apply(page);
  let accept = false, confirmations = 0;
  page.removeAllListeners('dialog');
  page.on('dialog', dialog => {
    if (dialog.type() === 'confirm') { confirmations++; return accept ? dialog.accept() : dialog.dismiss(); }
    return dialog.accept();
  });
  await page.locator('#positive-prompt').fill('My manually edited scene.');
  await page.locator('#prompt-assistant-restore-original').click();
  expect(confirmations).toBe(1);
  await expect(page.locator('#positive-prompt')).toHaveValue('My manually edited scene.');
  accept = true;
  await page.locator('#prompt-assistant-restore-original').click();
  await expect(page.locator('#positive-prompt')).toHaveValue(original);
  expect(confirmations).toBe(2);
});

test('removing a video keeps original text recoverable after saving and reloading', async ({ page }) => {
  page.on('dialog', dialog => dialog.type() === 'beforeunload' ? dialog.accept() : dialog.dismiss());
  await page.route('**/generate/upload/video', route => route.fulfill({ json: { name: 'reference.mp4', subfolder: 'users/preview' } }));
  await page.goto('/preview/generate'); await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await page.locator('[name="video_mode"][value="references"]').check();
  await page.locator('#minimax-video-file').setInputFiles({ name: 'reference.mp4', mimeType: 'video/mp4', buffer: Buffer.from('fixture') });
  await page.locator('#positive-prompt').fill(original);
  await page.locator('#prompt-assistant-open').click();
  await page.locator('#prompt-assistant-improve').click();
  await expect(page.locator('#prompt-assistant-apply')).toBeEnabled();
  const proposal = await page.locator('#prompt-assistant-draft').inputValue();
  await page.locator('#prompt-assistant-apply').click();
  await expect(page.locator('#positive-prompt')).toHaveValue(proposal);
  await page.locator('#minimax-video-remove').click();
  const restore = page.locator('#prompt-assistant-restore-original');
  await expect(restore).toBeEnabled();
  await expect(page.locator('#positive-prompt')).toHaveValue(proposal);
  await openStudioOptions(page, 'saving');
  await page.locator('#generation-draft-save').click();
  await expect(page.locator('#generation-draft-status')).toHaveText('Сохранено');
  await page.goto('/preview/generate'); await settlePage(page);
  await expect(restore).toBeVisible();
  await restore.click();
  await expect(page.locator('#positive-prompt')).toHaveValue(original);
  await expect(page.locator('[name="input_video"]')).toHaveValue('');
  await page.locator('#prompt-assistant-open').click();
  await expect(page.locator('#prompt-assistant-apply')).toBeDisabled();
});

test('failed restoration keeps the applied prompt and offers explicit retry', async ({ page }) => {
  const proposal = await apply(page);
  let failed = true, restores = 0;
  await page.route('**/generate/prompt-assistant/decision', route => {
    restores++;
    return route.fulfill(failed ? { status: 503, json: { error: 'Сохранение временно недоступно' } } : { json: { decision: 'kept_original' } });
  });
  await page.locator('#prompt-assistant-restore-original').click();
  await expect(page.locator('#prompt-assistant-launch-state')).toHaveText('Ошибка ассистента');
  await expect(page.locator('#positive-prompt')).toHaveValue(proposal);
  await expect(page.locator('#prompt-assistant-restore-original')).toBeEnabled();
  expect(restores).toBe(1);
  failed = false;
  await page.locator('#prompt-assistant-restore-original').click();
  await expect(page.locator('#positive-prompt')).toHaveValue(original);
  expect(restores).toBe(2);
});

test('a delayed restore response cannot overwrite new typing', async ({ page }) => {
  await apply(page);
  let release;
  const pending = new Promise(resolve => { release = resolve; });
  await page.route('**/generate/prompt-assistant/decision', async route => {
    await pending; return route.fulfill({ json: { decision: 'kept_original' } });
  });
  await page.locator('#prompt-assistant-restore-original').click();
  await expect(page.locator('#prompt-assistant-restore-original')).toBeDisabled();
  await page.locator('#positive-prompt').fill('New typing during the response.');
  release();
  await expect(page.locator('#prompt-assistant-launch-state')).toHaveText('Вариант неактуален');
  await expect(page.locator('#positive-prompt')).toHaveValue('New typing during the response.');
});
