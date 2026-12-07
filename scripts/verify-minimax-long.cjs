const { chromium, expect } = require('@playwright/test');
const fs = require('node:fs/promises');
const path = require('node:path');
const assert = require('node:assert/strict');

(async () => {
  const base = process.env.MINIMAX_LONG_BASE || 'http://127.0.0.1:8090';
  if (!['http://127.0.0.1:8090', 'https://ai.neurodock.ru'].includes(base)) throw new Error('Unsupported verification origin');
  const release = process.env.MINIMAX_LONG_RELEASE_NAME || '20261016-minimax-long-r2';
  if (!/^[a-z0-9-]+$/.test(release)) throw new Error('Invalid release name');
  const folder = path.resolve(__dirname, '../artifacts/production-release-' + release);
  const uiOnly = process.env.MINIMAX_LONG_UI_ONLY === 'true';
  const transition = process.env.MINIMAX_LONG_TRANSITION || 'continuous';
  const parts = Number(process.env.MINIMAX_LONG_PARTS || 2);
  assert.ok([2, 3].includes(parts));
  assert.ok(['continuous', 'cinematic'].includes(transition));
  if (uiOnly && process.env.MINIMAX_LONG_GENERATE === 'true') throw new Error('UI overlay cannot run a production generation');
  const assets = new Set(['generate.js', 'generation-video.js', 'generation-output.js', 'generation-assistant.js', 'style.css']);
  const sections = uiOnly ? await fs.readFile(path.join(folder, 'source/internal/gateway/templates/_generation_sections.html'), 'utf8') : '';
  const snippet = uiOnly ? sections.slice(sections.indexOf('        <div class="minimax-long-only"'), sections.indexOf('        <div class="minimax-aspect-controls">')) : '';
  await fs.mkdir(folder, { recursive: true });
  const browser = await chromium.launch({ headless: true });
  const report = [];
  try {
    for (const viewport of [{ width: 1280, height: 900 }, { width: 390, height: 844 }]) {
      const context = await browser.newContext({ viewport });
      await context.addCookies([{ name: 'gateway_session', value: process.env.GATEWAY_VERIFY_SESSION, url: base }]);
      const page = await context.newPage();
      const errors = [];
      const browserPreflights = [];
      let ownedJob, csrf, finished = false;
      page.on('pageerror', error => errors.push(error.message));
      try {
        await page.route('**/*', async route => {
          const request = route.request(), url = new URL(request.url());
          if (url.origin !== base) return route.abort();
          if (url.pathname === '/generate/preflight' && request.method() === 'POST') {
            browserPreflights.push(new URLSearchParams(request.postData()));
            return route.fulfill({ status: 200, contentType: 'application/json', body: '{"ok":true,"checks":[{"label":"Готовность workflow","level":"success","message":"Тест интерфейса"}]}' });
          }
          if (uiOnly && url.pathname === '/generate' && request.method() === 'GET') {
            const response = await route.fetch();
            const html = await response.text();
            const anchor = '        <div class="minimax-aspect-controls">';
            assert.ok(snippet && html.split(anchor).length === 2, 'Overlay insertion point changed');
            return route.fulfill({ response, body: html.replace(anchor, snippet + anchor) });
          }
          if (uiOnly && url.pathname.startsWith('/static/') && assets.has(url.pathname.slice(8))) {
            const name = url.pathname.slice(8);
            return route.fulfill({ status: 200, contentType: name.endsWith('.css') ? 'text/css' : 'text/javascript', body: await fs.readFile(path.join(folder, 'source/internal/gateway/static', name)) });
          }
          if (url.pathname.includes('draft') && request.method() === 'GET') return route.fulfill({ status: 404, contentType: 'application/json', body: '{}' });
          if (url.pathname === '/generate/jobs' && request.method() === 'GET') return route.fulfill({ status: 200, contentType: 'application/json', body: '{"jobs":[],"has_more":false}' });
          if (!['GET', 'HEAD'].includes(request.method())) return route.fulfill({ status: 409, contentType: 'application/json', body: '{"error":"verification_ui_read_only"}' });
          return route.continue();
        });
        await page.goto(base + '/generate', { waitUntil: 'networkidle' });
        await page.locator('.scenario-choice').filter({ hasText: 'Видео' }).click();
        await page.locator('[data-preset-id="minimax-h3-video"]').click();
        const model = page.locator('#generation-model');
        const id = await model.locator('option').evaluateAll(options => options.find(option => option.dataset.aihubOnly !== 'true' && option.textContent.includes('beta6') && !option.hidden && !option.disabled)?.value);
        assert.ok(id, 'Installed beta6 is unavailable');
        await model.selectOption(id);
        const toggle = page.locator('#minimax-long-enabled');
        await toggle.evaluate(element => { for (let parent = element.parentElement; parent; parent = parent.parentElement) if (parent.tagName === 'DETAILS') parent.open = true; });
        await toggle.check();
        await page.locator('[name="video_long_transition"]').selectOption(transition);
        const transitionFits = await page.locator('[name="video_long_transition"]').evaluate(select => {
          const style = getComputedStyle(select);
          const canvas = document.createElement('canvas');
          const painter = canvas.getContext('2d');
          painter.font = style.font;
          const textWidth = painter.measureText(select.selectedOptions[0].textContent).width;
          return textWidth + parseFloat(style.paddingLeft) + parseFloat(style.paddingRight) + 20 <= select.clientWidth;
        });
        assert.equal(transitionFits, true, 'Transition label is clipped');
        await expect(page.locator('input[name="video_mode"][value="references"]')).toBeChecked();
        await expect(page.locator('[name="video_duration_seconds"]')).toHaveValue('15');
        await page.locator('#minimax-long-parts').fill('6');
        await page.locator('#minimax-long-parts').dispatchEvent('change');
        await expect(page.locator('#minimax-long-summary')).toContainText('90 с');
        await page.locator('#minimax-long-parts').fill(String(parts));
        await page.locator('#minimax-long-parts').dispatchEvent('change');
        const prompt = page.locator('[name="positive_prompt"]');
        await prompt.fill('subject_definitions:\n<Subject 1>: The 35-year-old adult potter from <Picture 1>, with short dark hair, a navy jacket and a white shirt, seated at the wooden studio table with the same beige speckled ceramic cup.\nsummary:\nreference generation + video continuation. The potter first rotates the cup on the table, then lifts, inspects and returns it in one continuous scene.\nretention_analysis:\n<Picture 1>: referenced. Preserve the adult potter, navy jacket, white shirt, cup, wooden table and soft window lighting.\ndetailed_description:\nRealistic fixed medium shot. Same character, clothes, cup, room, lighting and camera position throughout.\noverall_soundscape:\nContinuous quiet studio ambience and subtle ceramic contact with the wooden table. No dialogue.\nnon_diegetic_music:\nN/A.');
        if (transition === 'cinematic') await prompt.fill((await prompt.inputValue()).replace('Realistic fixed medium shot. Same character, clothes, cup, room, lighting and camera position throughout.', 'Realistic cinematic coverage. Begin with a frontal medium shot; cut to a noticeably closer three-quarter view at the part boundary, staying on the same side of the action axis. Same character, clothes, cup, room and lighting throughout.'));
        await page.locator('.minimax-long-plan summary').click();
        const actions = [
          'The potter keeps the cup on the table and slowly rotates it once with both hands, then rests both hands on the table beside it.',
          (transition === 'cinematic' ? 'Cut on action to a close three-quarter view of the hands and cup from camera-left, on the same side of the action axis. The first frame is already in this new composition. ' : '') + 'Continuing from those resting hands, the potter lifts the same cup with both hands, inspects it, and gently returns it to the same place. End with relaxed hands beside the cup.'
        ];
        if (parts === 3) actions.push('The same cup is now back on the table and both hands are resting beside it. Keeping the same fixed camera, the potter slowly turns the cup by its handle with the right hand while the left hand steadies the base, inspects the rim, and finishes with both hands resting naturally beside the cup. Same person, clothes, room and light. No new objects or dialogue.');
        for (const [index, action] of actions.entries()) {
          await page.locator('#minimax-long-plan textarea').nth(index).fill(action);
          await page.locator('#minimax-long-plan textarea').nth(index).dispatchEvent('change');
        }
        await expect(page.locator('#minimax-long-plan-status')).toContainText(`${parts}/${parts}`);
        const values = await page.locator('#generation-form').evaluate(form => Object.fromEntries(new FormData(form)));
        assert.match(values.positive_prompt, /\[Shot 2\] At 00:15\.000/);
        for (const name of ['video_rife_enabled', 'video_rtx_enabled', 'video_sharpen_enabled']) {
          await expect(page.locator(`[name="${name}"]`)).toBeDisabled();
        }
        await page.locator('#generation-preflight-button').click();
        await expect.poll(() => browserPreflights.length).toBe(1);
        assert.equal(browserPreflights[0].get('video_long_enabled'), 'true');
        assert.equal(browserPreflights[0].get('video_long_parts'), String(parts));
        assert.equal(browserPreflights[0].get('video_long_context'), '39');
        assert.equal(browserPreflights[0].get('video_long_transition'), transition);
        assert.equal(browserPreflights[0].get('video_reference_audio'), 'false');
        await page.locator('#minimax-long-control').scrollIntoViewIfNeeded();
        await page.screenshot({ path: path.join(folder, `${uiOnly ? 'ui-overlay-' : ''}long-video-${viewport.width}.png`) });
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1);
        assert.equal(overflow, false, 'Page overflows horizontally');
        if (uiOnly) {
          await toggle.uncheck();
          await expect(page.locator('[name="video_duration_seconds"]')).toHaveValue('5');
          const baseModel = await model.locator('option').evaluateAll(options => options.find(option => option.value && option.dataset.family === 'minimax_h3' && option.dataset.aihubOnly !== 'true' && option.dataset.videoReferenceOnly !== 'true' && !option.hidden && !option.disabled)?.value);
          assert.ok(baseModel, 'Base FL2VA model is unavailable for mode-restoration test');
          await model.selectOption(baseModel);
          await page.locator('input[name="video_mode"][value="frames"]').check();
          await toggle.check();
          await toggle.uncheck();
          await expect(page.locator('input[name="video_mode"][value="frames"]')).toBeChecked();
          await page.locator('[data-preset-id="aihub-minimax-h3"]').click();
          await expect(page.locator('#minimax-long-control')).toBeHidden();
          assert.deepEqual(errors, []);
          report.push({ viewport, ui_overlay_only: true, browser_errors: 0, part_editor: true, ai_hub_unaffected: true });
          continue;
        }
        csrf = values.csrf;
        const photo = await fs.readFile(path.resolve(__dirname, '../artifacts/krea2-full-20261013/comfy-stage/input/gateway-krea-stage-reference.png'));
        const upload = await context.request.post(base + '/generate/upload/image', { multipart: { csrf, image: { name: 'minimax-long-own-test.png', mimeType: 'image/png', buffer: photo } }, headers: { Origin: base } });
        assert.ok(upload.ok(), 'Test reference upload failed');
        const file = await upload.json();
        const body = { ...values, csrf, template_id: 'minimax-h3-video', generation_workflow: 'minimax-h3-video', model: id,
          input_image: [file.subfolder, file.name].filter(Boolean).join('/'), video_mode: 'references', video_long_enabled: 'true', video_long_parts: String(parts), video_long_context: '39',
          input_audio: '', input_video: '', video_reference_audio: 'false',
          video_quality: '480', width: '352', height: '480', video_steps: '10', video_duration_seconds: '15', video_output_crf: '19',
          video_rife_enabled: 'false', video_rtx_enabled: 'false', video_sharpen_enabled: 'false', video_color_match: 'false',
          seed: '434343', loras_configured: 'true' };
        const preflight = await context.request.post(base + '/generate/preflight', { form: body, headers: { Origin: base }, timeout: 120000 });
        const result = await preflight.json();
        if (!preflight.ok() || !result.ok) throw new Error('Long-video preflight failed: ' + JSON.stringify(result));
        const invalid = await context.request.post(base + '/generate/preflight', { form: { ...body, positive_prompt: 'A cup on a table.' }, headers: { Origin: base }, timeout: 120000 });
        assert.notEqual((await invalid.json()).ok, true, 'Unplanned repeated clips accepted');
        assert.deepEqual(errors, []);
        const item = { viewport, transition, preflight: true, invalid_plan_rejected: true, browser_errors: errors.length, duration_seconds: parts * 15 };
        report.push(item);
        if (process.env.MINIMAX_LONG_GENERATE === 'true' && viewport.width === 1280) {
          body.client_request_id = crypto.randomUUID();
          const accepted = await context.request.post(base + '/generate/run', { form: body, headers: { Origin: base }, timeout: 120000 });
          const receipt = await accepted.json();
          if (!accepted.ok() || !receipt.job_id) throw new Error('Run rejected: ' + JSON.stringify(receipt));
          ownedJob = receipt.job_id;
          item.job_id = ownedJob;
          await fs.writeFile(path.join(folder, 'receipt.json'), JSON.stringify({ job_id: ownedJob, request_id: receipt.request_id }));
          process.stdout.write(JSON.stringify({ job_id: ownedJob, accepted: true }) + '\n');
          let status, previous = '';
          const deadline = Date.now() + 20 * 60 * 1000;
          while (Date.now() < deadline) {
            await new Promise(resolve => setTimeout(resolve, 5000));
            status = await (await context.request.get(base + '/generate/recover?request_id=' + encodeURIComponent(receipt.request_id))).json();
            if (status.job_state !== previous) {
              previous = status.job_state;
              process.stdout.write(JSON.stringify({ job_id: ownedJob, state: previous }) + '\n');
            }
            if (['completed', 'failed', 'cancelled'].includes(previous)) { finished = true; break; }
          }
          await fs.writeFile(path.join(folder, 'live.json'), JSON.stringify(status, null, 2));
          assert.equal(status?.job_state, 'completed', 'Long-video test failed or timed out');
          let details;
          for (let attempt = 0; attempt < 15; attempt++) {
            details = await (await context.request.get(base + '/generate/jobs/detail?job_id=' + encodeURIComponent(ownedJob))).json();
            if (details.job?.media?.length) break;
            await new Promise(resolve => setTimeout(resolve, 2000));
          }
          const media = details.job?.media || [];
          assert.equal(media.length, 1);
          assert.equal(media[0].media_type, 'video');
          const download = await context.request.get(base + media[0].url);
          assert.ok(download.ok(), 'Result is not downloadable');
          await fs.writeFile(path.join(folder, 'result.mp4'), await download.body());
          await fs.writeFile(path.join(folder, 'outputs.json'), JSON.stringify(details, null, 2));
          item.state = status.job_state;
        }
      } finally {
        if (ownedJob && !finished) await context.request.post(base + '/generate/jobs/cancel', { form: { csrf, job_id: ownedJob }, headers: { Origin: base } });
        await context.close();
      }
    }
    await fs.writeFile(path.join(folder, uiOnly ? 'verification-ui-overlay.json' : base.startsWith('https:') ? 'verification-public.json' : 'verification.json'), JSON.stringify(report, null, 2));
    process.stdout.write(JSON.stringify(report) + '\n');
  } finally { await browser.close(); }
})().catch(error => { process.stderr.write(error.stack + '\n'); process.exitCode = 1; });
