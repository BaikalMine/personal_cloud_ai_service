const { test, expect } = require('@playwright/test');
const { installPreviewClock, settlePage, chooseWorkflow, openStudioOptions, closeStudioOptions, assertNoViewportOverflow } = require('./helpers.cjs');

test('Detailer is opt-in and native MiniMax presets stop at 720p', async ({ page }, info) => {
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  const field = name => page.locator(`[name="${name}"]`);
  const duration = field('video_duration_seconds');
  const detailer = field('video_v12_detailer');
  const detailerQuality = field('video_v12_detailer_quality');
  const detailerWarning = page.locator('#minimax-detailer-experimental');
  const quality = field('video_quality');
  await page.locator('[name="video_mode"][value="frames"]').check();
  const entry = page.locator('[data-video-open-processing]');
  if (await entry.isVisible()) {
    await entry.evaluate(el => el.scrollIntoView({block:'center'}));
    if (info.project.name === 'mobile-390') await page.screenshot({path: info.outputPath('detailer-entry.png')});
    await entry.click();
  } else {
    await openStudioOptions(page, 'processing');
  }
  await expect(detailer).toBeVisible();
  await expect(detailer).not.toBeChecked();
  await expect(detailerQuality).toBeDisabled();
  await expect(duration).toHaveAttribute('max', '60');
  expect(await quality.locator('option').evaluateAll(options => options.map(option => option.value))).toEqual(['360', '480', '720']);
  await field('video_rtx_enabled').check();
  await detailer.check();
  await expect(detailerQuality).toBeEnabled();
  await expect(detailerQuality).toHaveValue('1080');
  await expect(detailerWarning).toBeHidden();
  await expect(detailerQuality.locator('option[value="1440"]')).toHaveText('До 1440p · Experimental');
  await detailerQuality.selectOption('1440');
  await expect(page.locator('#generation-summary-title')).toContainText('→ 1440p');
  await expect(detailerWarning).toBeVisible();
  await expect(detailerWarning).toContainText('VRAM или ОЗУ');
  const edit = page.getByRole('button', { name: 'V12 Detailer', exact: true });
  await edit.click();
  await expect(detailerQuality).toBeHidden();
  await expect(detailerWarning).toBeVisible();
  await expect(detailer).toBeChecked();
  await edit.click();
  await expect(detailerQuality).toBeVisible();
  await expect(detailerQuality).toHaveAttribute('aria-describedby', 'minimax-detailer-experimental');
  await assertNoViewportOverflow(page);
  await detailerQuality.evaluate(el => el.closest('section').scrollIntoView({block:'center'}));
  await page.screenshot({path: info.outputPath('detailer-processing.png')});
  const submittedQuality = () => detailerQuality.evaluate(el => new FormData(el.form).get(el.name));
  expect(await submittedQuality()).toBe('1440');
  await expect(field('video_rtx_enabled')).not.toBeChecked();
  await expect(duration).toHaveAttribute('max', '15');
  const submitted = () => detailer.evaluate(el => new FormData(el.form).has('video_v12_detailer'));
  expect(await submitted()).toBe(true);
  await field('video_v12_post').check();
  await expect(detailer).not.toBeChecked();
  await expect(detailerWarning).toBeHidden();
  expect(await submittedQuality()).toBeNull();
  await expect(duration).toHaveAttribute('max', '60');
  await detailer.check();
  await closeStudioOptions(page);
  await page.locator('[name="video_mode"][value="references"]').check();
  await expect(detailer).toBeDisabled();
  expect(await submitted()).toBe(false);
  await expect(duration).toHaveAttribute('max', '60');
  await assertNoViewportOverflow(page);
  for (const id of ['aihub-minimax-h3', 'minimax-h3-motion']) {
    await chooseWorkflow(page, id);
    await openStudioOptions(page, 'processing');
    await expect(detailer).toBeVisible();
    expect(await quality.locator('option').evaluateAll(options => options.map(option => option.value))).toEqual(['360', '480', '720']);
    await detailer.check();
    expect(await submitted()).toBe(true);
    await detailerQuality.selectOption('1440');
    await expect(detailerWarning).toBeVisible();
    await detailerQuality.selectOption('720');
    await expect(detailerWarning).toBeHidden();
    expect(await submittedQuality()).toBe('720');
    await assertNoViewportOverflow(page);
    await closeStudioOptions(page);
  }
});

test('MiniMax V12 submits only options supported by the selected mode', async ({ page }, info) => {
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await expect(page.locator('#studio-workflow-current')).toContainText('V12');
  await expect(page.locator('#generation-model option:checked')).toContainText('V12');
  const field = name => page.locator(`[name="${name}"]`);
  const frames = page.locator('[name="video_mode"][value="frames"]');
  const references = page.locator('[name="video_mode"][value="references"]');
  const audio = field('video_v12_audio_sync');
  const face = field('video_v12_face');
  const post = field('video_v12_post');
  const ref = field('video_v12_refmod_1');
  await frames.check();
  await expect(audio).not.toBeChecked();
  await audio.check();
  await expect(field('video_v12_audio_start')).toBeEnabled();
  await field('video_v12_audio_start').fill('2');
  await ref.selectOption('gateway-shared/synthetic.safetensors');
  await field('video_v12_ref_use_1').selectOption('pictures');
  await assertNoViewportOverflow(page);
  await audio.scrollIntoViewIfNeeded();
  await page.screenshot({path: info.outputPath('minimax-v12-inputs.png')});
  await openStudioOptions(page, 'processing');
  await face.check();
  await field('video_rtx_enabled').check();
  await post.check();
  await expect(field('video_rtx_enabled')).not.toBeChecked();
  const values = () => page.locator('#positive-prompt').evaluate(el => Object.fromEntries(new FormData(el.form)));
  expect(await values()).toMatchObject({
    video_v12_face: 'true', video_v12_post: 'true', video_v12_audio_sync: 'true',
    video_v12_audio_start: '2', video_v12_ref_use_1: 'pictures',
  });
  await post.scrollIntoViewIfNeeded();
  await page.screenshot({path: info.outputPath('minimax-v12-processing.png')});
  await closeStudioOptions(page);
  await references.check();
  await expect(audio).toBeDisabled();
  await expect(face).toBeDisabled();
  expect(await values()).not.toHaveProperty('video_v12_audio_sync');
  expect(await values()).not.toHaveProperty('video_v12_face');
  await chooseWorkflow(page, 'aihub-minimax-h3');
  await expect(ref).toBeDisabled();
  expect(await values()).not.toHaveProperty('video_v12_refmod_1');
  await assertNoViewportOverflow(page);
});

test('MiniMax V12 restores the last background edit and saved inputs in a new tab', async ({ page, context }) => {
  const prompt = 'A glass vase turns slowly under soft light.';
  await installPreviewClock(page);
  await page.addInitScript(() => {
    const original = window.fetch;
    window.fetch = function (url, options) {
      if (url === '/generate/draft' && options?.method === 'POST') window.lastDraftKeepalive = options.keepalive;
      return original.call(this, url, options);
    };
  });
  await page.route('**/generate/upload/audio', route => route.fulfill({ json: { name: 'sound.wav', subfolder: 'users/preview' } }));
  await page.goto('/preview/generate');
  await settlePage(page);
  await expect(page.locator('#generation-draft-status')).not.toHaveText('Загружаем...');
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await page.locator('[name="video_mode"][value="frames"]').check();
  await page.locator('[name="video_v12_audio_sync"]').check();
  await page.locator('[name="video_v12_audio_start"]').fill('2');
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole('button', { name: 'Выбрать AI-Gateway-Krea2-product.png', exact: true }).click();
  await page.locator('#minimax-audio-file').setInputFiles({
    name: 'sound.wav', mimeType: 'audio/wav', buffer: Buffer.from('synthetic audio fixture'),
  });
  // Wait for the upload to be bound to the saved draft, not just for text autosave.
  await expect.poll(async () => page.evaluate(async () => {
    const result = await (await fetch('/generate/draft', { cache: 'no-store' })).json();
    return (result.draft?.assets || []).filter(asset => asset.available).map(asset => asset.field).sort();
  })).toEqual(['input_audio', 'input_image']);

  const sent = page.waitForRequest(request => request.method() === 'POST' &&
    new URL(request.url()).pathname === '/generate/draft' &&
    new URLSearchParams(request.postData()).get('positive_prompt') === prompt);
  await page.locator('#positive-prompt').evaluate((input, value) => {
    input.value = value;
    input.dispatchEvent(new Event('input', { bubbles: true }));
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
    document.dispatchEvent(new Event('visibilitychange'));
  }, prompt);
  await sent;
  expect(await page.evaluate(() => window.lastDraftKeepalive)).toBe(true);
  await page.close();

  const reopened = await context.newPage();
  await reopened.goto('/preview/generate');
  await expect(reopened.locator('#positive-prompt')).toHaveValue(prompt);
  await expect(reopened.locator('[name="video_v12_audio_sync"]')).toBeChecked();
  await expect(reopened.locator('[name="video_v12_audio_start"]')).toHaveValue('2');
  await expect(reopened.locator('#minimax-audio-state')).toHaveText('Восстановлено из черновика');
  await expect(reopened.locator('[data-image-slot="1"] [data-image-state]')).toHaveText('Восстановлено из черновика');
});
