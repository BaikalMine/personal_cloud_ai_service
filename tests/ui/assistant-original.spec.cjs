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

async function saveAndReload(page) {
  await openStudioOptions(page, 'saving');
  await page.locator('#generation-draft-save').click();
  await expect(page.locator('#generation-draft-status')).toHaveText('Сохранено');
  await page.goto('/preview/generate');
  await settlePage(page);
}

test('switching Krea2 checkpoints preserves the approved prompt and submits manual edits', async ({ page }) => {
  let requests = 0;
  page.on('request', request => {
    if (request.method() === 'POST' && /\/generate\/prompt-assistant(\/jobs)?$/.test(request.url())) requests++;
  });
  await page.route('**/generate/preflight', route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.route('**/generate/run', route => route.fulfill({ json: { state: 'queued', job_id: 'preview-job' } }));
  const proposal = await apply(page);
  const model = page.locator('#generation-model');
  await expect(model).toHaveValue('krea2:test');
  await model.selectOption('krea2:turbo', { force: true });
  await expect(page.locator('#positive-prompt')).toHaveValue(proposal);
  await expect(page.locator('#prompt-assistant-launch-state')).toHaveText('Выбор сохранён');
  const edited = proposal + ' Add a blue ribbon.';
  await page.locator('#positive-prompt').fill(edited);
  await model.selectOption('krea2:test', { force: true });
  await model.selectOption('krea2:turbo', { force: true });
  await saveAndReload(page);
  await expect(model).toHaveValue('krea2:turbo');
  await expect(page.locator('#prompt-assistant-restore-original')).toBeVisible();
  await expect(page.locator('#positive-prompt')).toHaveValue(edited);
  const sent = page.waitForRequest('**/generate/run', { timeout: 6000 });
  await page.locator('#generation-submit').click();
  const body = new URLSearchParams((await sent).postData());
  expect(body.get('model')).toBe('krea2:turbo');
  expect(body.get('positive_prompt')).toBe(edited);
  expect(body.get('assistant_action')).toBe('edited_after_apply');
  expect(requests).toBe(1);
});

test('keeping a stale suggestion never replaces manual edits with the old original', async ({ page }) => {
  await apply(page);
  const resumed = [];
  page.on('request', request => {
    if (request.method() === 'GET' && request.url().includes('/generate/prompt-assistant/jobs?')) resumed.push(request.url());
  });
  const edited = 'The scene I actually want to generate.';
  await page.locator('#positive-prompt').fill(edited);
  await page.locator('#prompt-assistant-open').click();
  await page.locator('#prompt-assistant-options > summary').click();
  await page.locator('#prompt-assistant-think').click();
  await expect(page.locator('#prompt-assistant-stale')).toBeVisible();
  await page.locator('#prompt-assistant-keep').click();
  await expect(page.locator('#prompt-assistant')).toBeHidden();
  await expect(page.locator('#positive-prompt')).toHaveValue(edited);
  await saveAndReload(page);
  await expect(page.locator('#positive-prompt')).toHaveValue(edited);
  await expect(page.locator('#prompt-assistant-launch-state')).toHaveText('Выбор сохранён');
  expect(resumed).toHaveLength(0);
});

test('original is reachable after apply and draft reload without opening the keyboard', async ({ page }, info) => {
  const proposal = await apply(page);
  const restore = page.getByRole('button', { name: 'Вернуть мой текст', exact: true });
  await expect(restore).toBeVisible();
  await restore.scrollIntoViewIfNeeded();
  await assertNoViewportOverflow(page, 'restore original prompt');
  await page.screenshot({ path: info.outputPath('restore-original-available.png') });
  await saveAndReload(page);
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
