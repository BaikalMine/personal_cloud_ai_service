const { chromium, expect } = require('@playwright/test');
const fs = require('node:fs/promises');
const path = require('node:path');

(async () => {
  const base = 'http://127.0.0.1:8090';
  if (!process.env.GATEWAY_VERIFY_SESSION) throw new Error('Missing temporary session');
  const report = path.resolve(__dirname, '../artifacts/production-release-20261013-generation-fixes-r1');
  const browser = await chromium.launch({ headless: true });
  const results = [];
  try {
    for (const viewport of [{ width: 1280, height: 900 }, { width: 390, height: 844 }]) {
      const context = await browser.newContext({ viewport });
      await context.addCookies([{ name: 'gateway_session', value: process.env.GATEWAY_VERIFY_SESSION, url: base }]);
      const page = await context.newPage();
      const errors = [];
      page.on('pageerror', error => errors.push(error.message));
      // Keep user drafts and GPU tasks untouched during UI verification.
      await page.route('**/*', async route => {
        const request = route.request(), url = new URL(request.url());
        if (url.origin !== base) return route.abort();
        if (url.pathname.includes('draft') && request.method() === 'GET') {
          return route.fulfill({ status: 404, contentType: 'application/json', body: '{}' });
        }
        if (!['GET', 'HEAD'].includes(request.method())) {
          return route.fulfill({ status: 409, contentType: 'application/json', body: '{"error":"verification_read_only"}' });
        }
        return route.continue();
      });
      await page.goto(base + '/generate', { waitUntil: 'networkidle' });
      await page.locator('.scenario-choice').filter({ hasText: 'Видео' }).click();
      await page.locator('.generation-workflow-choice[data-preset-id="minimax-h3-video"]').click();
      const model = page.locator('#generation-model');
      const option = model.locator('option').filter({ hasText: 'H3 Eros Max beta6' });
      await expect(option).toHaveCount(1);
      await expect(option).toBeEnabled();
      const modelID = await option.getAttribute('value');
      await model.selectOption(modelID);
      const steps = page.locator('[name="video_steps"]');
      await expect(steps).toHaveValue('10');
      await expect(steps).toHaveAttribute('min', '8');
      await expect(steps).toHaveAttribute('max', '12');
      await expect(page.locator('[name="video_shift_video"]')).toHaveValue('10');
      await expect(page.locator('[name="video_shift_audio"]')).toHaveValue('3');
      await expect(page.locator('[name="video_turbo"]')).toBeDisabled();
      const payload = await page.evaluate(() => {
        const form = document.querySelector('#generation-model').form;
        return Object.fromEntries(new FormData(form).entries());
      });
      Object.assign(payload, { positive_prompt: 'A ceramic vase on a table in a quiet room.',
        negative_prompt: '', width: '384', height: '704', video_quality: '480',
        video_duration_seconds: '5', video_steps: '10', video_shift_video: '10', video_shift_audio: '3',
        video_mode: 'references', loras_configured: 'true' });
      for (const key of Object.keys(payload)) {
        if (/^lora_\d+$/.test(key) || /^input_(image|video|audio)/.test(key)) payload[key] = '';
      }
      delete payload.video_turbo;
      delete payload.video_reference_audio;
      // Preflight is validation only; never submit /generate/run or /prompt.
      const response = await context.request.post(base + '/generate/preflight', {
        form: payload, headers: { Origin: base }, timeout: 120000,
      });
      const preflight = await response.json();
      if (!response.ok() || !preflight.ok) throw new Error('beta6 preflight failed: ' + JSON.stringify(preflight));
      await page.locator('.scenario-choice').filter({ hasText: 'Изображение' }).click();
      await page.locator('.generation-workflow-choice[data-preset-id="krea2-ultra"]').click();
      await page.locator('[data-studio-settings-target="lora"]').click();
      const lora = page.locator('.krea-lora-settings');
      await expect(lora).toHaveAttribute('class', /krea-lora-settings/);
      const enabled = await lora.evaluate(section => {
        for (let ancestor = section.parentElement; ancestor; ancestor = ancestor.parentElement) {
          if (ancestor.tagName === 'DETAILS') ancestor.open = true;
        }
        const select = section.querySelector('[name="lora_1"]');
        return !section.hidden && !select.disabled && select.options.length > 1;
      });
      if (!enabled) throw new Error('Ultra LoRA controls are unavailable');
      await expect(lora.locator('[name="lora_1"]')).toBeVisible();
      await page.locator('#generation-cfg').evaluate(input => {
        input.value = '2'; input.dispatchEvent(new Event('input', { bubbles: true }));
      });
      await lora.scrollIntoViewIfNeeded();
      await page.screenshot({ path: path.join(report, `lora-${viewport.width}.png`) });
      if (errors.length) throw new Error('Browser errors: ' + errors.join('; '));
      results.push({ viewport, beta6_available: true, beta6_profile: '10 steps; 10/3 shift; 8-12 allowed',
        beta6_preflight: true, ultra_lora_enabled: true, browser_errors: errors.length, gpu_generation_submitted: false });
      await context.close();
    }
    await fs.writeFile(path.join(report, 'browser-verification.json'), JSON.stringify(results, null, 2));
    process.stdout.write(JSON.stringify(results) + '\n');
  } finally { await browser.close(); }
})().catch(error => { process.stderr.write(error.stack + '\n'); process.exitCode = 1; });
