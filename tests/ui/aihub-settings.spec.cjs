const { test, expect } = require('@playwright/test');
const { settlePage, chooseWorkflow, openStudioOptions, closeStudioOptions, assertNoViewportOverflow } = require('./helpers.cjs');

test('AIHUB video settings stay accessible, reach preflight and restore the selected model', async ({ page }, info) => {
  let submitted;
  await page.route('**/generate/upload/video', route => route.fulfill({ json: { name: 'fixture.mp4', subfolder: 'users/preview' } }));
  await page.route('**/generate/preview/video', route => route.fulfill({ status: 422 }));
  await page.route('**/generate/preflight', route => {
    submitted = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.route('**/generate/prompt-assistant/jobs', route => {
    const request = new URLSearchParams(route.request().postData());
    const id = request.get('request_id');
    return route.fulfill({ json: {
      id, state: 'completed', context: request.get('context'), original: request.get('prompt'), original_audio: request.get('aihub_audio_prompt'),
      result: { correlation_id: id, prompt: 'The toy train slowly crosses the bridge.', audio_prompt: 'Soft wheel clicks, no music.', model: 'fixture' },
    } });
  });
  await page.route('**/generate/prompt-assistant/decision', route => {
    const request = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { decision: request.get('decision') } });
  });
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, 'aihub-minimax-h3');
  if (info.project.name === 'mobile-390') await page.setViewportSize({ width: 320, height: 800 });
  const field = name => page.locator(`[name="${name}"]`);
  const profile = page.locator('#generation-aihub-model-profile');
  await page.getByRole('button', { name: 'Быстро', exact: true }).click();
  await expect(profile).toHaveText('Шаги: 6');
  await page.locator('#generation-model').selectOption('minimax:aihub-v1');
  await expect(profile).toHaveText('Шаги: 8');
  await expect(field('aihub_steps')).toHaveAttribute('min', '8');
  await expect(field('aihub_steps')).toHaveAttribute('max', '12');
  await page.getByRole('button', { name: 'Стандарт', exact: true }).click();
  await expect(page.locator('#generation-model')).toHaveValue('minimax:aihub-regular');
  await expect(profile).toHaveText('Шаги: 25');
  await expect(page.locator('#minimax-duration-range')).toHaveText('5–15 секунд');
  await expect(page.locator('.studio-video-frame')).toBeVisible();
  await assertNoViewportOverflow(page, 'AIHUB video frame');
  await openStudioOptions(page, 'sampling');
  await field('aihub_steps').fill('23');
  await expect(profile).toHaveText('Шаги: 23');
  await page.locator('#studio-settings-sampling [name="seed"]:visible').fill('123');
  await page.screenshot({ path: info.outputPath('aihub-sampling.png') });

  await closeStudioOptions(page);
  await page.getByRole('button', { name: 'Звук и озвучка' }).click();
  await expect(page.getByRole('tab', { name: 'Звук', exact: true })).toHaveAttribute('aria-selected', 'true');
  await expect(field('aihub_audio_source')).toBeVisible();
  await expect(field('aihub_audio_prompt')).toBeHidden();
  await field('aihub_audio_source').selectOption('ltx');
  await field('aihub_audio_prompt').fill('Quiet train sounds and birdsong.');
  await field('aihub_audio_negative').fill('No music.');
  await field('aihub_voice_conversion').check();
  await expect(page.locator('#studio-settings-audio #minimax-audio-reference')).toBeVisible();
  await field('aihub_voice_conversion').uncheck();
  await assertNoViewportOverflow(page, 'AIHUB audio');
  await page.locator('#studio-settings .studio-settings-body').evaluate(element => { element.scrollTop = 0; });
  await page.screenshot({ path: info.outputPath('aihub-audio-ltx.png') });
  await closeStudioOptions(page);
  await expect(page.getByRole('button', { name: 'Звук и озвучка' })).toBeFocused();
  await page.getByRole('button', { name: 'Обработка видео' }).click();
  await expect(page.getByRole('tab', { name: 'Обработка' })).toHaveAttribute('aria-selected', 'true');
  await field('aihub_mask').selectOption('sam3');
  await field('aihub_mask_prompt').fill('toy train');
  await field('aihub_fg_enabled').check();
  await field('aihub_fg_multiplier').selectOption('3');
  await field('aihub_dlss_enabled').check();
  await field('aihub_dlss_strength').fill('0.5');
  await field('video_rtx_enabled').check();
  await field('video_rtx_scale').fill('1.5');
  await field('video_rtx_quality').selectOption('HIGH');
  await assertNoViewportOverflow(page, 'AIHUB processing');
  await page.screenshot({ path: info.outputPath('aihub-processing.png') });

  await openStudioOptions(page, 'saving');
  await expect(field('video_output_crf')).toHaveAttribute('min', '14');
  await expect(field('video_output_crf')).toHaveAttribute('max', '32');
  await field('video_output_crf').fill('21');
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('#minimax-video-file').setInputFiles({ name: 'fixture.mp4', mimeType: 'video/mp4', buffer: Buffer.from('test payload') });
  await page.locator('#positive-prompt').fill('A toy train moves slowly.');
  await page.locator('#generation-preflight-button').click();
  await expect.poll(() => submitted?.get('model')).toBe('minimax:aihub-regular');
  for (const [name, value] of Object.entries({
    aihub_steps: '23', seed: '123', aihub_audio_source: 'ltx', aihub_audio_negative: 'No music.',
    aihub_mask: 'sam3', aihub_mask_prompt: 'toy train', aihub_fg_multiplier: '3', aihub_dlss_strength: '0.5',
    video_rtx_enabled: 'true', video_rtx_scale: '1.5', video_rtx_quality: 'HIGH', video_output_crf: '21',
  })) expect(submitted.get(name), name).toBe(value);

  await closeStudioOptions(page);
  await page.locator('#prompt-assistant-open').click();
  await page.locator('#prompt-assistant-improve').click();
  await expect(page.locator('#prompt-assistant-audio-text')).toHaveValue('Soft wheel clicks, no music.');
  await expect(field('aihub_audio_prompt')).toHaveValue('Quiet train sounds and birdsong.');
  await page.locator('#prompt-assistant-apply').click();
  await expect(field('aihub_audio_prompt')).toHaveValue('Soft wheel clicks, no music.');
  await expect(page.locator('#prompt-assistant-close')).toBeHidden();

  await openStudioOptions(page, 'saving');
  await page.locator('#generation-draft-save').click();
  await expect(page.locator('#generation-draft-status')).toHaveText('Сохранено');
  await page.reload();
  await settlePage(page);
  await expect(page.locator('#generation-model')).toHaveValue('minimax:aihub-regular');
  await openStudioOptions(page, 'sampling');
  await expect(field('aihub_steps')).toHaveValue('23');
  await expect(page.locator('#studio-settings-sampling [name="seed"]:visible')).toHaveValue('123');
  await openStudioOptions(page, 'audio');
  await expect(field('aihub_audio_prompt')).toHaveValue('Soft wheel clicks, no music.');
  await openStudioOptions(page, 'processing');
  await expect(field('aihub_mask_prompt')).toHaveValue('toy train');
  await expect(field('video_rtx_scale')).toHaveValue('1.5');
  await openStudioOptions(page, 'saving');
  await expect(field('video_output_crf')).toHaveValue('21');
});

test('AIHUB explains when a fast model is unavailable', async ({ page }) => {
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await page.locator('#generation-model').evaluate(select => {
    for (const option of select.options) {
      if (option.dataset.aihubOnly === 'true' && option.dataset.videoIntegratedTurbo === 'true') option.dataset.available = 'false';
    }
  });
  await chooseWorkflow(page, 'aihub-minimax-h3');
  await expect(page.getByRole('button', { name: 'Быстро', exact: true })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Стандарт', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('#generation-aihub-model-profile')).toContainText('Шаги: 25 · Быстрый режим недоступен');
});
