const { test, expect } = require('@playwright/test');
const { settlePage, chooseWorkflow, openStudioOptions, closeStudioOptions, assertNoViewportOverflow } = require('./helpers.cjs');

function silentWav() {
  const pcmBytes = 16000;
  const wav = Buffer.alloc(44 + pcmBytes);
  wav.write('RIFF', 0); wav.writeUInt32LE(wav.length - 8, 4);
  wav.write('WAVEfmt ', 8); wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20); wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(8000, 24); wav.writeUInt32LE(16000, 28);
  wav.writeUInt16LE(2, 32); wav.writeUInt16LE(16, 34);
  wav.write('data', 36); wav.writeUInt32LE(pcmBytes, 40);
  return wav;
}

test('ordinary MiniMax offers Turbo only with the matching installed adapter', async ({ page }) => {
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  const frameMode = page.locator('[name="video_mode"][value="frames"]');
  const referencesMode = page.locator('[name="video_mode"][value="references"]');
  const turbo = page.locator('#minimax-video-turbo');
  const description = page.locator('#minimax-video-turbo-description');
  const steps = page.locator('#minimax-video-steps');
  await frameMode.check();
  await openStudioOptions(page, 'sampling');
  await expect(turbo).toBeDisabled();
  await expect(description).toContainText('Доступен в режиме «По референсам»');
  await closeStudioOptions(page);
  await referencesMode.check();
  await openStudioOptions(page, 'sampling');
  await expect(turbo).toBeEnabled();
  await turbo.check();
  await expect(steps).toHaveValue('4');
  await closeStudioOptions(page);
  await frameMode.check();
  await openStudioOptions(page, 'sampling');
  await expect(turbo).not.toBeChecked();
  await expect(turbo).toBeDisabled();
  await expect(steps).toHaveValue('25');
});

test('ordinary MiniMax matches the whole video and preserves the manual fields', async ({ page }, info) => {
  let body;
  await page.route('**/generate/preview/video', route => route.fulfill({ status: 422 }));
  await page.route('**/generate/upload/video', route => route.fulfill({ json: { name: 'motion.mp4', subfolder: 'users/preview' } }));
  await page.route('**/generate/preflight', route => {
    body = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  const toggle = page.locator('#minimax-match-reference-duration');
  await expect(toggle).toBeDisabled();
  await page.locator('[name="video_mode"][value="references"]').check();
  await expect(toggle).toBeVisible();
  const manual = page.locator('#minimax-video-duration');
  const start = page.locator('[name="video_reference_start"]');
  const fragment = page.locator('[name="video_reference_duration"]');
  await manual.fill('9');
  await start.fill('2');
  await fragment.fill('4');
  await page.locator('#minimax-video-file').setInputFiles({ name: 'motion.mp4', mimeType: 'video/mp4', buffer: Buffer.from('synthetic') });
  await page.locator('#minimax-video-preview-media').evaluate(video => {
    Object.defineProperty(video, 'duration', { configurable: true, value: 7.625 });
    video.dispatchEvent(new Event('loadedmetadata'));
  });
  await toggle.check();
  await expect(page.locator('#minimax-reference-duration-status')).toContainText('7,625');
  for (const field of [manual, start, fragment]) { await expect(field).toBeHidden(); await expect(field).toBeDisabled(); }
  await page.locator('#positive-prompt').fill('A red toy car pauses and turns.');
  await page.locator('#generation-preflight-button').click();
  await expect.poll(() => body?.get('video_match_reference_duration')).toBe('true');
  expect(body.get('video_reference_output_frames')).toBeNull();
  expect(body.get('aihub_match_duration')).toBeNull();
  await toggle.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath('minimax-matched-duration.png') });
  await toggle.uncheck();
  for (const [field, value] of [[manual, '9'], [start, '2'], [fragment, '4']]) {
    await expect(field).toBeVisible();
    await expect(field).toHaveValue(value);
  }
  await chooseWorkflow(page, 'aihub-minimax-h3');
  await expect(toggle).toBeDisabled();
  await expect(page.locator('#aihub-match-duration')).toBeVisible();
});

test('photo scene keeps one-pass generation by default and restores opt-in fragments', async ({ page }, info) => {
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  const scene = page.locator('[name="video_photo_motion"]');
  const parts = page.locator('[name="video_photo_motion_parts"]');
  const originalAudio = page.locator('[name="video_reference_audio"]');
  await expect(scene).toBeHidden();
  await page.locator('[name="video_mode"][value="references"]').check();
  await expect(scene).toBeVisible();
  await expect(parts).toBeHidden();
  await scene.check();
  await expect(parts).toBeVisible();
  await expect(page.locator('#minimax-video-reference .upload-slot-label')).toHaveText('Видео · обязательно');
  await expect(page.locator('[data-image-slot="1"] [data-image-slot-label]')).toHaveText('Фото сцены и персонажа · обязательно');
  await expect(page.locator('[data-image-slot="2"]')).toBeHidden();
  await expect(parts).not.toBeChecked();
  await expect(originalAudio).toBeDisabled();
  await expect(page.locator('[name="video_reference_duration"]')).toBeDisabled();
  await page.locator('#minimax-video-preview-media').evaluate(video => {
    Object.defineProperty(video, 'duration', { configurable: true, value: 21 });
    video.dispatchEvent(new Event('loadedmetadata'));
  });
  await expect.poll(() => scene.evaluate(el => el.validationMessage)).toContain('длиннее 15 секунд');
  await parts.check();
  await expect(parts).toBeChecked();
  await expect.poll(() => scene.evaluate(el => el.validationMessage)).toBe('');
  await parts.scrollIntoViewIfNeeded();
  await assertNoViewportOverflow(page);
  if (['desktop-1440', 'mobile-390'].includes(info.project.name)) {
    await page.screenshot({ path: info.outputPath('minimax-photo-motion.png') });
  }
  await chooseWorkflow(page, 'aihub-minimax-h3');
  await expect(scene).toBeDisabled();
  await expect(parts).toBeDisabled();
  await chooseWorkflow(page, 'minimax-h3-video');
  await expect(scene).toBeChecked();
  await expect(parts).toBeChecked();
  await parts.uncheck();
  await expect(parts).not.toBeChecked();
  await scene.uncheck();
  await expect(originalAudio).toBeEnabled();
});

test('ordinary MiniMax preserves native video settings and excludes AIHUB audio options', async ({ page }, info) => {
  let submitted;
  await page.route('**/generate/upload/audio', route => route.fulfill({ json: { name: 'reference.wav', subfolder: 'users/preview' } }));
  await page.route('**/generate/preflight', route => {
    submitted = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, 'aihub-minimax-h3');
  await chooseWorkflow(page, 'minimax-h3-video');
  if (info.project.name === 'mobile-390') await page.setViewportSize({ width: 320, height: 800 });

  const field = name => page.locator(`[name="${name}"]`);
  await expect(page.locator('#generation-model')).toHaveValue('minimax:h3');
  await expect(page.locator('#minimax-video-duration')).toHaveAttribute('max', '60');
  await expect(page.locator('.studio-video-frame')).toBeVisible();
  await field('video_quality').selectOption('480');
  await field('video_duration_seconds').fill('6');
  await page.locator('[name="video_mode"][value="frames"]').check();
  await expect(page.locator('#minimax-reference-media')).toBeHidden();
  await page.locator('[name="video_mode"][value="references"]').check();
  await expect(page.locator('#minimax-audio-reference')).toBeVisible();
  await expect(field('video_audio_start')).toBeVisible();
  await expect(field('video_reference_start')).toBeVisible();
  await expect(field('video_reference_duration')).toBeVisible();
  await expect(field('video_reference_audio')).toBeVisible();
  await expect(field('aihub_audio_source')).toBeHidden();
  await assertNoViewportOverflow(page, 'MiniMax references');
  await page.locator('#minimax-audio-reference').scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath('minimax-references.png') });

  await openStudioOptions(page, 'sampling');
  await expect(field('video_steps')).toHaveValue('25');
  await expect(field('video_steps')).toHaveAttribute('min', '20');
  await field('video_turbo').check();
  await expect(field('video_steps')).toHaveValue('4');
  await expect(field('video_steps')).toHaveAttribute('min', '4');
  await expect(field('video_steps')).toHaveAttribute('max', '8');
  await field('video_steps').fill('7');
  await page.locator('#studio-settings-sampling [name="seed"]:visible').fill('745');
  await expect(page.getByRole('tab', { name: 'Звук', exact: true })).toBeHidden();
  await assertNoViewportOverflow(page, 'MiniMax generation settings');
  await page.screenshot({ path: info.outputPath('minimax-generation.png') });
  await openStudioOptions(page, 'processing');
  await field('video_rtx_enabled').check();
  await field('video_rtx_scale').fill('1.5');
  await openStudioOptions(page, 'saving');
  await expect(field('video_output_crf')).toHaveAttribute('max', '51');
  await field('video_output_crf').fill('21');
  await page.locator('#generation-draft-save').click();
  await expect(page.locator('#generation-draft-status')).toHaveText('Сохранено');

  await page.reload();
  await settlePage(page);
  await expect(field('video_duration_seconds')).toHaveValue('6');
  await expect(field('video_quality')).toHaveValue('480');
  await expect(page.locator('[name="video_mode"][value="references"]')).toBeChecked();
  await openStudioOptions(page, 'sampling');
  await expect(field('video_turbo')).toBeChecked();
  await expect(field('video_steps')).toHaveValue('7');
  await openStudioOptions(page, 'processing');
  await expect(field('video_rtx_scale')).toHaveValue('1.5');
  await openStudioOptions(page, 'saving');
  await expect(field('video_output_crf')).toHaveValue('21');
  await closeStudioOptions(page);
  await page.locator('#minimax-audio-file').setInputFiles({ name: 'sample.wav', mimeType: 'audio/wav', buffer: silentWav() });
  await expect(page.locator('#minimax-audio-preview')).toBeVisible();
  await field('video_audio_start').fill('0.25');
  await page.locator('#positive-prompt').fill('A toy train rolls through a small station. Soft wheels and birdsong.');
  await page.locator('#generation-preflight-button').click();
  await expect.poll(() => submitted?.get('generation_workflow')).toBe('minimax-h3-video');
  for (const [name, value] of Object.entries({
    model: 'minimax:h3', video_mode: 'references', video_quality: '480', video_duration_seconds: '6',
    video_turbo: 'true', video_steps: '7', seed: '745', video_rtx_enabled: 'true', video_rtx_scale: '1.5',
    video_output_crf: '21', input_audio: 'users/preview/reference.wav', video_audio_start: '0.25',
  })) expect(submitted.get(name), name).toBe(value);
  expect([...submitted.keys()].filter(name => name.startsWith('aihub_'))).toEqual([]);
});

test('ordinary MiniMax sends RTX interpolation and upscale in one workflow', async ({ page }, info) => {
  let submitted;
  await page.route('**/generate/preflight', route => {
    submitted = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await openStudioOptions(page, 'processing');
  const field = name => page.locator(`[name="${name}"]`);
  await field('video_rife_enabled').check();
  await expect(field('video_interpolation_engine')).toHaveValue('rife');
  await expect(field('video_rife_checkpoint')).toBeVisible();
  await field('video_interpolation_engine').selectOption('rtx');
  await expect(field('video_rife_checkpoint')).toBeHidden();
  await expect(field('video_rife_multiplier')).toBeVisible();
  const motion = page.getByRole('button', { name: 'Плавность движения', exact: true });
  await expect(motion).toHaveAttribute('aria-expanded', 'true');
  await motion.click();
  await expect(field('video_rife_multiplier')).toBeHidden();
  await expect(field('video_rife_enabled')).toBeChecked();
  await motion.press('Enter');
  await expect(field('video_rife_multiplier')).toBeVisible();
  await expect(field('video_interpolation_engine')).toHaveValue('rtx');
  await field('video_rtx_enabled').check();
  await expect(motion).toHaveAttribute('aria-expanded', 'false');
  await expect(field('video_rife_multiplier')).toBeHidden();
  await field('video_rtx_scale').fill('1.5');
  await assertNoViewportOverflow(page, 'MiniMax RTX interpolation');
  await page.screenshot({ path: info.outputPath('minimax-rtx-controls.png') });
  await openStudioOptions(page, 'saving');
  await page.locator('#generation-draft-save').click();
  await expect(page.locator('#generation-draft-status')).toHaveText('Сохранено');
  await page.reload();
  await settlePage(page);
  await openStudioOptions(page, 'processing');
  await expect(field('video_interpolation_engine')).toHaveValue('rtx');
  await expect(field('video_rife_checkpoint')).toBeHidden();
  await expect(field('video_rtx_scale')).toHaveValue('1.5');
  await closeStudioOptions(page);
  await page.locator('#positive-prompt').fill('A toy train passes a station in a single locked shot.');
  await page.locator('#generation-preflight-button').click();
  await expect.poll(() => submitted?.get('video_interpolation_engine')).toBe('rtx');
  for (const [name, value] of Object.entries({
    generation_workflow: 'minimax-h3-video', video_rife_enabled: 'true', video_rife_multiplier: '2',
    video_rtx_enabled: 'true', video_rtx_scale: '1.5',
  })) expect(submitted.get(name), name).toBe(value);
  expect(submitted.has('aihub_fg_enabled')).toBe(false);
});

test('ordinary MiniMax names the sampler and recovers the interruption after reconnection', async ({ page }) => {
  let started, lookup;
  let launches = 0;
  let connected = true;
  let socket;
  const interruption = 'ComfyUI прервал генерацию на этапе сэмплирования. Источник остановки не указан.';
  const running = () => ({ request_id: started, job_id: 'minimax-reconnect-job', prompt_id: 'minimax-reconnect-prompt', kind: 'single', state: 'running', workflow_id: 'minimax-h3-video' });
  await page.routeWebSocket('**/generate/ws', ws => { socket = ws; });
  await page.route('**/generate/preflight', route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.route('**/generate/run', route => {
    launches++;
    const fields = new URLSearchParams(route.request().postData());
    expect(fields.get('generation_workflow')).toBe('minimax-h3-video');
    started = fields.get('client_request_id');
    return route.fulfill({ json: running() });
  });
  await page.route('**/generate/status?*', route => connected ? route.fulfill({ json: running() }) : route.abort('internetdisconnected'));
  await page.route('**/generate/submission?*', route => {
    if (!connected) return route.abort('internetdisconnected');
    lookup = new URL(route.request().url()).searchParams.get('request_id');
    return route.fulfill({ json: { ...running(), state: 'error', message: interruption, error_code: 'comfy_execution_interrupted' } });
  });
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, 'minimax-h3-video');
  await page.locator('#positive-prompt').fill('A paper boat floats down a shallow stream.');
  await page.locator('#generation-submit').click();
  await expect(page.locator('#generation-result')).toHaveAttribute('data-submission-state', 'running');
  await expect.poll(() => Boolean(socket)).toBe(true);
  socket.send(JSON.stringify({ type: 'progress', data: { prompt_id: 'minimax-reconnect-prompt', node: '14', value: 3, max: 25 } }));
  await expect(page.locator('#generation-stage')).toHaveText('Генерация видео и звука');
  await expect(page.locator('#generation-stage-detail')).toHaveText('3 из 25 шагов');
  connected = false;
  await expect(page.locator('#generation-result')).toHaveAttribute('data-submission-state', 'recovering');
  expect(lookup).toBeUndefined();
  connected = true;
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(page.locator('#generation-result')).toHaveAttribute('data-submission-state', 'finished');
  await expect(page.locator('#generation-status')).toHaveText(interruption);
  expect(lookup).toBe(started);
  expect(launches).toBe(1);
});

test('long MiniMax restores committed part progress and elapsed time after reload', async ({ page }, info) => {
  let launches = 0, requestID, recoveredID;
  let state = 'queued', elapsed;
  let progress = { stage: 'sampling', part: 1, parts: 2, completed_parts: 0 };
  const status = () => ({ request_id: requestID, job_id: 'minimax-long-resume-job', prompt_id: 'minimax-long-resume-prompt', kind: 'single', state, elapsed, long_video_progress: state === 'running' ? progress : undefined });
  await page.route('**/generate/preflight', route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.route('**/generate/run', route => {
    launches++;
    const fields = new URLSearchParams(route.request().postData());
    expect(fields.get('video_long_enabled')).toBe('true');
    requestID = fields.get('client_request_id');
    return route.fulfill({ json: status() });
  });
  await page.route('**/generate/status?*', route => route.fulfill({ json: status() }));
  await page.route('**/generate/submission?*', route => {
    recoveredID = new URL(route.request().url()).searchParams.get('request_id');
    return route.fulfill({ json: status() });
  });
  await page.clock.install();
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, 'minimax-h3-video');
  await openStudioOptions(page, 'series');
  await page.locator('#minimax-long-enabled').check();
  await closeStudioOptions(page);
  await page.locator('#positive-prompt').fill('[Shot 1] A toy train approaches a bridge.\n[Shot 2] At 00:15.000, The train crosses the bridge.');
  await page.locator('#generation-submit').click();
  const clock = page.locator('#generation-elapsed');
  await expect(page.locator('#generation-stage')).toHaveText('В очереди ComfyUI');
  await expect(clock).toBeHidden();
  state = 'running';
  elapsed = { milliseconds: 74000, running: true };
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(page.locator('#generation-stage')).toHaveText('Генерация части 1 из 2');
  await expect(clock).toBeVisible();
  await expect(clock.locator('time')).toHaveText(/00:01:1[45]/);
  await page.clock.runFor(2200);
  await expect(clock.locator('time')).toHaveText(/00:01:1[6-9]/);
  progress = { stage: 'sampling', part: 2, parts: 2, completed_parts: 1 };
  elapsed = { milliseconds: 131000, running: true };
  await page.reload();
  await expect(page.locator('#generation-stage')).toHaveText('Генерация части 2 из 2');
  await expect(page.locator('#generation-progressbar')).toHaveAttribute('aria-valuenow', '50');
  await expect(clock.locator('time')).toHaveText(/00:02:1[12]/);
  await assertNoViewportOverflow(page, 'Elapsed generation timer');
  await page.screenshot({ path: info.outputPath('long-video-elapsed.png') });
  expect(recoveredID).toBe(requestID);
  progress = { stage: 'assembly', parts: 2, completed_parts: 2 };
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(page.locator('#generation-stage')).toHaveText('Собираем длинное видео');
  await expect(page.locator('#generation-progressbar')).not.toHaveAttribute('aria-valuenow', /.+/);
  progress = { stage: 'saving', completed_parts: 0 };
  await expect(page.locator('#generation-stage')).toHaveText('Сохраняем результат');
  state = 'cancelled';
  elapsed = { milliseconds: 137000, running: false };
  await page.evaluate(() => window.dispatchEvent(new Event('online')));
  await expect(clock.locator('span')).toHaveText('Заняло');
  await expect(clock.locator('time')).toHaveText('00:02:17');
  await page.clock.runFor(2200);
  await expect(clock.locator('time')).toHaveText('00:02:17');
  expect(launches).toBe(1);
});

test('sampling step, speed and stage ETA survive reload without an admin WebSocket', async ({ page }, info) => {
  const promptID = 'abcdef01-abc0-abc0-abc0-000000000000';
  let requestID, recoveredID, launches = 0, sockets = 0;
  let progress = { prompt_id: promptID, node: '14', step: 1, total: 25 };
  const running = () => ({
    request_id: requestID, job_id: 'stage-progress-job', prompt_id: promptID, kind: 'single',
    state: 'running', workflow_id: 'minimax-h3-video', stage_progress: progress,
  });
  await page.route('**/preview/generate', async route => {
    const response = await route.fetch();
    await route.fulfill({ response, body: (await response.text()).replace('data-generation-live-progress="true"', 'data-generation-live-progress="false"') });
  });
  await page.routeWebSocket('**/generate/ws', () => { sockets++; });
  await page.route('**/generate/preflight', route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.route('**/generate/run', route => {
    requestID = new URLSearchParams(route.request().postData()).get('client_request_id');
    launches++;
    return route.fulfill({ json: running() });
  });
  await page.route('**/generate/status?*', route => route.fulfill({ json: running() }));
  await page.route('**/generate/submission?*', route => {
    recoveredID = new URL(route.request().url()).searchParams.get('request_id');
    return route.fulfill({ json: running() });
  });
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, 'minimax-h3-video');
  await page.locator('#positive-prompt').fill('A paper boat floats past a small bridge.');
  await page.locator('#generation-submit').click();
  const label = page.locator('#generation-stage');
  const steps = page.locator('#generation-stage-detail');
  const timing = page.locator('#generation-stage-timing');
  const eta = page.locator('#generation-stage-eta');
  await expect(steps).toHaveText('1 из 25 шагов');
  await expect(timing).toBeHidden();
  progress = { ...progress, step: 2, milliseconds_per_step: 17820, remaining_milliseconds: 409000 };
  await expect(steps).toHaveText('2 из 25 шагов');
  await expect(page.locator('#generation-step-time')).toHaveText('17,82 с/шаг');
  await expect(eta).toHaveText('≈ 6:49 до конца этапа');
  await expect(page.locator('#generation-progressbar')).toHaveAttribute('aria-valuenow', '8');
  await page.reload();
  await expect(label).toHaveText('Генерация видео и звука');
  await expect(steps).toHaveText('2 из 25 шагов');
  await expect(eta).toHaveText('≈ 6:49 до конца этапа');
  expect(recoveredID).toBe(requestID);
  expect(launches).toBe(1);
  expect(sockets).toBe(0);
  await assertNoViewportOverflow(page, 'Persistent step timing');
  await timing.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath('restored-stage-timing.png') });
  progress = { ...progress, step: 25, remaining_milliseconds: 0 };
  await expect(steps).toHaveText('25 из 25 шагов');
  await expect(eta).toBeHidden();
  progress = { prompt_id: promptID, node: '15', step: 0, total: 0 };
  await expect(label).toContainText('Декодирование');
  await expect(timing).toBeHidden();
  await expect(page.locator('#generation-progressbar')).not.toHaveAttribute('aria-valuenow', /.+/);
});

for (const preset of ['minimax-h3-video', 'aihub-minimax-h3']) {
  test(`${preset} can keep the first photo ratio or use the manual frame`, async ({ page }, info) => {
    let submitted;
    await page.route('**/preview/generate', async route => {
      const response = await route.fetch();
      const body = (await response.text()).replace('data-max-video-generation-quality="720"', 'data-max-video-generation-quality="1440"');
      await route.fulfill({ response, body });
    });
    await page.route('**/generate/upload/image', route => route.fulfill({ json: { name: 'portrait.png', subfolder: 'users/preview' } }));
    await page.route('**/generate/preflight', route => {
      submitted = new URLSearchParams(route.request().postData());
      return route.fulfill({ json: { ok: true, checks: [] } });
    });
    await page.goto('/preview/generate');
    await settlePage(page);
    await page.locator('[data-workflow-id="minimax-h3-video"]').click();
    await chooseWorkflow(page, preset);
    if (preset === 'aihub-minimax-h3') await page.locator('[name="aihub_mode"][value="photo"]').check();
    else await page.locator('[name="video_mode"][value="references"]').check();
    const keep = page.getByRole('checkbox', { name: 'Сохранить пропорции первого фото' });
    const format = page.locator('#minimax-video-aspect');
    const resolution = page.locator('#minimax-video-resolution-preview');
    await expect(keep).toBeHidden();
    for (const [quality, short, long] of [['360', 352, 640], ['480', 480, 864], ['720', 704, 1280], ['1080', 1056, 1920], ['1440', 1440, 2560]]) {
      await page.locator('#minimax-video-quality').selectOption(quality);
      await format.selectOption('9:16');
      await expect(resolution).toContainText(`${short} × ${long}`);
      await format.selectOption('16:9');
      await expect(resolution).toContainText(`${long} × ${short}`);
    }
    await page.locator('#minimax-video-quality').selectOption('480');
    await format.selectOption('16:9');
    const portrait = await page.evaluate(() => {
      const canvas = document.createElement('canvas');
      canvas.width = 600; canvas.height = 800;
      canvas.getContext('2d').fillRect(0, 0, 600, 800);
      return canvas.toDataURL('image/png').split(',')[1];
    });
    await page.locator('#source-image').setInputFiles({ name: 'portrait.png', mimeType: 'image/png', buffer: Buffer.from(portrait, 'base64') });
    await expect(keep).toBeVisible();
    await expect(keep).toBeChecked();
    await expect(format).toBeDisabled();
    await expect(resolution).toContainText('480 × 640');
    await keep.scrollIntoViewIfNeeded();
    await assertNoViewportOverflow(page, preset);
    await page.screenshot({ path: info.outputPath('reference-aspect.png') });
    await page.locator('#positive-prompt').fill('A ceramic vase turns slowly on a display stand.');
    await page.locator('#generation-preflight-button').click();
    await expect.poll(() => submitted?.get('video_use_source_aspect')).toBe('true');
    await keep.uncheck();
    await expect(format).toBeEnabled();
    await expect(format).toHaveValue('16:9');
    await expect(resolution).toContainText('864 × 480');
    await page.locator('#generation-preflight-button').click();
    await expect.poll(() => submitted?.get('video_use_source_aspect')).toBe('false');
    expect(submitted.get('video_aspect')).toBe('16:9');
    expect(submitted.get('input_image')).toBe('users/preview/portrait.png');
  });
}
