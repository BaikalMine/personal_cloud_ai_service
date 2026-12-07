const { chromium } = require('playwright');
const fs = require('node:fs');
const path = require('node:path');

(async () => {
  const browser = await chromium.launch();
  const source = process.env.SMOKE_SOURCE || 'prompt';
  const refiner = process.env.SMOKE_REFINER || 'flux';
  if (!['prompt', 'video'].includes(source)) throw new Error('Invalid smoke source');
  if (!['flux', 'qwen21'].includes(refiner)) throw new Error('Invalid smoke refiner');
  const output = `/workspace/artifacts/aihub-v2-20261001/production${refiner === 'qwen21' ? '-qwen21' : ''}${source === 'video' ? '-video' : ''}`;
  fs.mkdirSync(output, { recursive: true });
  try {
    const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
    await context.addCookies([{ name: 'gateway_session', value: process.env.SMOKE_SESSION, url: 'http://host.docker.internal:8090' }]);
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.goto('http://host.docker.internal:8090/generate');
    await page.locator('[data-comfy-generation]').waitFor();
    await page.waitForTimeout(1500);
    await page.locator('[data-workflow-id="minimax-h3-video"]').click();
    await page.locator('[data-preset-id="aihub-minimax-h3"]').click();
    await page.locator('[name="aihub_mode"][value="carousel"]').check();
    await page.locator('.aihub-advanced > summary').click();
    await page.locator('[name="aihub_carousel_pipeline"]').selectOption('v2');
    await page.locator('[name="aihub_carousel_refiner"]').selectOption(refiner);
    await page.locator('[name="aihub_carousel_source"]').selectOption(source);
    await page.locator('[name="aihub_photo_count"]').fill('2');
    await page.locator('[name="video_quality"]').selectOption('480');
    await page.locator('[name="video_duration_seconds"]').fill('5');
    await page.locator('[data-image-slot="1"] [data-image-file]').setInputFiles('/workspace/artifacts/full-workflow-test-20260920/portrait-2.png');
    if (source === 'video') {
      await page.locator('#minimax-video-file').setInputFiles('/workspace/artifacts/dlss-stream-20260922/live.mp4');
    }
    await page.locator('#positive-prompt').fill('The clearly adult woman from <Picture 1> wears a green blazer and white blouse. A medium portrait shot in a bright room. She smiles naturally, turns slightly toward the window, then looks at the camera. Preserve her face, hair and clothing. No speech.');
    const enabled = page.locator('#prompt-assistant-enabled');
    if (await enabled.count()) await enabled.uncheck({ force: true });
    const preflight = page.waitForResponse(r => r.url().endsWith('/generate/preflight') && r.request().method() === 'POST');
    await page.locator('#generation-preflight-button').click();
    const check = await (await preflight).json();
    if (!check.ok) throw new Error('Preflight failed: ' + JSON.stringify(check));
    console.log(JSON.stringify({ preflight: 'passed', source, refiner, count: 2 }));
    const launch = page.waitForResponse(r => r.url().includes('/generate/run') && r.request().method() === 'POST', { timeout: 30000 });
    await page.locator('#generation-submit').click();
    const response = await launch;
    const run = await response.json();
    const jobID = run.job_id || run.job?.job_id;
    if (!response.ok() || !jobID) throw new Error('Launch failed: ' + JSON.stringify(run));
    fs.writeFileSync(path.join(output, 'launch.json'), JSON.stringify({ job_id: jobID, state: run.state }));
    console.log(JSON.stringify({ launched: true, job_id: jobID }));
    let last = '';
    const deadline = Date.now() + 15 * 60 * 1000;
    while (Date.now() < deadline) {
      const detail = await context.request.get(`http://host.docker.internal:8090/generate/jobs/detail?job_id=${encodeURIComponent(jobID)}`);
      if (!detail.ok()) throw new Error('Job status HTTP ' + detail.status());
      const job = (await detail.json()).job;
      if (job.state !== last) { last = job.state; console.log(JSON.stringify({ state: last, job_id: jobID })); }
      if (['completed', 'succeeded', 'done'].includes(job.state) || job.job_state === 'completed' || job.job_state === 'succeeded') {
        const result = { job_id: jobID, state: job.state, job_state: job.job_state, duration_seconds: job.duration_seconds, media_count: job.media.length, media: job.media, page_errors: errors };
        fs.writeFileSync(path.join(output, 'result.json'), JSON.stringify(result, null, 2));
        if (job.media.length !== 2 || errors.length) throw new Error('Wrong output count or page errors');
        for (const [index, media] of job.media.entries()) {
          const url = media.url || media.download_url || media.preview_url;
          if (!url) throw new Error('Missing output URL');
          const image = await context.request.get(new URL(url, 'http://host.docker.internal:8090').href);
          if (!image.ok()) throw new Error('Output download HTTP ' + image.status());
          fs.writeFileSync(path.join(output, `output-${index + 1}.png`), await image.body());
        }
        await page.screenshot({ path: path.join(output, 'result-ui.png'), fullPage: true });
        console.log(JSON.stringify({ completed: true, duration_seconds: job.duration_seconds, media_count: job.media.length, page_errors: errors.length }));
        return;
      }
      if (['failed', 'cancelled', 'error'].includes(job.state) || ['failed', 'cancelled'].includes(job.job_state)) {
        fs.writeFileSync(path.join(output, 'failure.json'), JSON.stringify({ job_id: jobID, state: job.state, message: job.message, error_code: job.error_code }));
        throw new Error(`Generation ${job.state}: ${job.message}`);
      }
      await page.waitForTimeout(2000);
    }
    throw new Error('Test deadline exceeded; inspect saved job ID before further action');
  } finally { await browser.close(); }
})().catch(error => { console.error(error.message); process.exitCode = 1; });
