const { chromium, expect } = require('@playwright/test');
const fs = require('node:fs/promises');
const path = require('node:path');
const assert = require('node:assert/strict');
const video = require('../internal/gateway/static/generation-video.js');

(async () => {
  const base = process.env.MINIMAX_ASSISTANT_BASE;
  const release = process.env.MINIMAX_ASSISTANT_RELEASE;
  const transition = process.env.MINIMAX_ASSISTANT_TRANSITION || 'continuous';
  assert.ok(['http://127.0.0.1:8090', 'https://ai.neurodock.ru'].includes(base));
  assert.match(release, /^[a-z0-9-]+$/);
  const folder = path.resolve(__dirname, '../artifacts/production-release-' + release);
  const browser = await chromium.launch({ headless: true });
  const report = [];
  try {
    if (process.env.MINIMAX_ASSISTANT_READ_ID) {
      const id = process.env.MINIMAX_ASSISTANT_READ_ID;
      assert.match(id, /^[a-zA-Z0-9_-]{16,64}$/);
      const context = await browser.newContext();
      try {
        await context.addCookies([{ name: 'gateway_session', value: process.env.GATEWAY_VERIFY_SESSION, url: base }]);
        const response = await context.request.get(base + '/generate/prompt-assistant/jobs?id=' + encodeURIComponent(id));
        assert.ok(response.ok());
        const result = await response.json();
        await fs.writeFile(path.join(folder, 'assistant-result.json'), JSON.stringify(result, null, 2));
        process.stdout.write(JSON.stringify({ state: result.state, characters: result.result?.prompt?.length, usage: result.result?.usage,
          headings: result.result?.prompt?.split('\n').filter(line => /^(?:subject_definitions|summary|retention_analysis|detailed_description|overall_soundscape|non_diegetic_music)/i.test(line)).map(line => line.slice(0, 100)) }) + '\n');
      } finally { await context.close(); }
      return;
    }
    for (const viewport of [{ width: 1280, height: 900 }, { width: 390, height: 844 }]) {
      const context = await browser.newContext({ viewport });
      await context.addCookies([{ name: 'gateway_session', value: process.env.GATEWAY_VERIFY_SESSION, url: base }]);
      const page = await context.newPage();
      const errors = [];
      let ownedID, csrf, final, submissions = 0, streamedCharacters = 0;
      const real = viewport.width === 1280 && process.env.MINIMAX_ASSISTANT_RUN === 'true';
      let replay;
      if (process.env.MINIMAX_ASSISTANT_REPLAY_ID) {
        assert.equal(process.env.MINIMAX_ASSISTANT_RUN, 'false', 'Replay must never invoke the model');
        const response = await context.request.get(base + '/generate/prompt-assistant/jobs?id=' + encodeURIComponent(process.env.MINIMAX_ASSISTANT_REPLAY_ID));
        assert.ok(response.ok());
        replay = await response.json();
        assert.equal(replay.state, 'completed');
      }
      page.on('pageerror', error => errors.push(error.message));
      await page.route('**/*', route => {
        const request = route.request(), url = new URL(request.url());
        if (url.origin !== base) return route.abort();
        if (url.pathname.includes('draft') && request.method() === 'GET') return route.fulfill({ status: 404, contentType: 'application/json', body: '{}' });
        if (url.pathname === '/generate/jobs' && request.method() === 'GET') return route.fulfill({ status: 200, contentType: 'application/json', body: '{"jobs":[],"has_more":false}' });
        if ((real || replay) && request.method() === 'POST' && url.pathname === '/generate/prompt-assistant/jobs' && submissions === 0) {
          const body = new URLSearchParams(request.postData());
          ownedID = body.get('request_id');
          assert.match(ownedID, /^[a-zA-Z0-9_-]{16,64}$/);
          assert.equal(body.get('video_long_parts'), '20');
          assert.equal(body.get('video_long_enabled'), 'true');
          assert.equal(body.get('video_long_transition'), transition);
          csrf = body.get('csrf');
          submissions++;
          if (replay) {
            assert.equal(body.get('context'), replay.context, 'Saved result has another workflow context');
            assert.equal(body.get('prompt'), replay.original);
            return route.fulfill({ status: 202, contentType: 'application/json', body: JSON.stringify({ ...replay, id: ownedID, result: { ...replay.result, correlation_id: ownedID } }) });
          }
          return route.continue();
        }
        if ((real || replay) && request.method() === 'POST' && url.pathname === '/generate/prompt-assistant/decision') {
          const body = new URLSearchParams(request.postData());
          assert.equal(body.get('correlation_id'), ownedID);
          if (replay) return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ decision: body.get('decision') }) });
          return route.continue();
        }
        if (!['GET', 'HEAD'].includes(request.method())) return route.fulfill({ status: 409, contentType: 'application/json', body: '{"error":"verification_ui_read_only"}' });
        return route.continue();
      });
      page.on('response', async response => {
        try {
          const url = new URL(response.url());
          if (url.pathname !== '/generate/prompt-assistant/jobs' || !response.ok()) return;
          const payload = await response.json();
          if (payload.id !== ownedID) return;
          if (payload.progress?.prompt) streamedCharacters = Math.max(streamedCharacters, payload.progress.prompt.length);
          if (['completed', 'failed', 'cancelled'].includes(payload.state)) final = payload;
        } catch (_) {}
      });
      try {
        await page.goto(base + '/generate', { waitUntil: 'networkidle' });
        await page.locator('.scenario-choice').filter({ hasText: 'Видео' }).click();
        await page.locator('[data-preset-id="minimax-h3-video"]').click();
        const model = page.locator('#generation-model');
        const id = await model.locator('option').evaluateAll(options => options.find(option => option.dataset.aihubOnly !== 'true' && option.textContent.includes('beta6') && !option.hidden && !option.disabled)?.value);
        assert.ok(id, 'Installed MiniMax model unavailable');
        await model.selectOption(id);
        const toggle = page.locator('#minimax-long-enabled');
        await toggle.evaluate(element => { for (let parent = element.parentElement; parent; parent = parent.parentElement) if (parent.tagName === 'DETAILS') parent.open = true; });
        await toggle.check();
        await page.locator('[name="video_long_transition"]').selectOption(transition);
        const prompt = page.locator('#positive-prompt'), draft = page.locator('#prompt-assistant-draft');
        for (const [parts, limit] of [[2, 7200], [6, 13600], [20, 36000]]) {
          await page.locator('#minimax-long-parts').fill(String(parts));
          await page.locator('#minimax-long-parts').dispatchEvent('change');
          await expect(prompt).toHaveAttribute('maxlength', String(limit));
          await expect(draft).toHaveAttribute('maxlength', String(limit));
        }
        const item = { viewport, transition, limits: [7200, 13600, 36000], browser_errors: errors };
        if (real || replay) {
          await prompt.fill(replay?.original || 'Create a coherent five-minute documentary-style film in 20 consecutive 15-second parts about a clearly adult potter, age 35, finishing and presenting one blue ceramic cup in a sunlit workshop. Keep the same person, navy work jacket, white shirt, wooden table, cup, window light and locked medium camera throughout. Follow a calm logical progression: examine the finished cup, inspect its rim and handle, polish the surface with a cloth, compare it against a small color sample, place it on a display stand, then present the finished cup. Allocate these actions gradually across all 20 parts, never redo a completed action or teleport an object. Only the final part concludes the film. No speech and no music, only quiet continuous workshop sounds. Give each part a concrete physically plausible action and an explicit ending state that the next part continues, around 500-900 characters per part.');
          if (!replay && transition === 'cinematic') await prompt.fill((await prompt.inputValue()).replace('window light and locked medium camera throughout.', 'window light throughout. Use coherent cinematic coverage with a motivated hard cut on each 15-second boundary, noticeably different medium, three-quarter and close-up views while keeping the same side of the action axis.'));
          await page.locator('#prompt-assistant-open').click();
          await page.locator('#prompt-assistant-think').uncheck();
          const started = Date.now();
          await page.locator('#prompt-assistant-improve').click();
          const deadline = Date.now() + 30 * 60 * 1000;
          let announced = false;
          while (!final && Date.now() < deadline) {
            if (ownedID && !announced) {
              announced = true;
              process.stdout.write(JSON.stringify({ assistant_job: ownedID, submitted: !replay, ui_replay: Boolean(replay), parts: 20 }) + '\n');
            }
            await new Promise(resolve => setTimeout(resolve, 1000));
          }
          assert.equal(final?.state, 'completed', final?.status || 'Assistant test timed out');
          await fs.writeFile(path.join(folder, replay ? `assistant-ui-replay-${viewport.width}.json` : 'assistant-result.json'), JSON.stringify(final, null, 2));
          const result = final.result;
          const timeline = video.longTimeline(result.prompt, 20);
          assert.equal(timeline.length, 20);
          assert.ok(timeline.every(part => part.valid));
          if (transition === 'cinematic') assert.match(result.prompt, /\bcuts?\b/i);
          assert.ok(result.prompt.length > 7000, 'Real plan did not exercise the raised prompt cap');
          assert.ok(result.prompt.length <= 36000);
          assert.equal(result.policy.num_ctx, 131072);
          assert.equal(result.policy.num_predict, 19456);
          assert.equal(result.policy.timeout_ms, 28 * 60000);
          assert.equal(result.usage.done_reason, 'stop');
          assert.ok(result.usage.completion_tokens > 0);
          for (const section of ['subject_definitions', 'summary', 'retention_analysis', 'detailed_description', 'overall_soundscape', 'non_diegetic_music']) assert.ok(result.prompt.includes(section + ':'), section);
          await expect(draft).toHaveValue(result.prompt);
          await page.screenshot({ path: path.join(folder, `assistant-review-${viewport.width}.png`) });
          await page.locator('#prompt-assistant-apply').click();
          await expect(prompt).toHaveValue(result.prompt);
          await expect(page.locator('#minimax-long-plan-status')).toContainText('20/20');
          const restored = await (await context.request.get(base + '/generate/prompt-assistant/jobs?id=' + encodeURIComponent(replay?.id || ownedID))).json();
          assert.equal(restored.result.prompt, result.prompt);
          await fs.writeFile(path.join(folder, replay ? `assistant-ui-replay-${viewport.width}.json` : 'assistant-result.json'), JSON.stringify(final, null, 2));
          Object.assign(item, { job_id: ownedID, completed: true, elapsed_ms: Date.now() - started, characters: result.prompt.length,
            parts: timeline.length, streamed_characters: streamedCharacters, usage: result.usage, policy: result.policy, restored: true, applied: true, submissions,
            ...(replay ? { ui_replay_of_saved_response: replay.id, model_invocations: 0, decisions_mocked: true } : {}) });
          process.stdout.write(JSON.stringify({ assistant_job: replay?.id || ownedID, completed: true, ui_replay: Boolean(replay), characters: item.characters, tokens: result.usage.completion_tokens }) + '\n');
          await page.locator('#prompt-assistant-restore-original').click();
          await expect(prompt).toHaveValue(replay?.original || final.original);
          await expect(page.locator('#minimax-long-plan-status')).toContainText('0/20');
          item.original_restored = true;
        }
        await page.locator('#minimax-long-control').scrollIntoViewIfNeeded();
        await page.screenshot({ path: path.join(folder, `assistant-limits-${viewport.width}.png`) });
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1), false);
        await toggle.uncheck();
        await expect(prompt).toHaveAttribute('maxlength', '7000');
        await expect(draft).toHaveAttribute('maxlength', '7000');
        assert.deepEqual(errors, []);
        report.push(item);
      } finally {
        if (ownedID && !final && csrf && !replay) await context.request.post(base + '/generate/prompt-assistant/jobs/cancel', { form: { id: ownedID, csrf }, headers: { Origin: base } }).catch(() => {});
        await context.close();
      }
    }
  } finally {
    await fs.writeFile(path.join(folder, 'assistant-verification.json'), JSON.stringify(report, null, 2));
    await browser.close();
  }
})().catch(error => { process.stderr.write(error.stack + '\n'); process.exitCode = 1; });
