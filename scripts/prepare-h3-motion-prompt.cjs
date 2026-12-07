const assert = require('node:assert/strict');
const { randomUUID } = require('node:crypto');
const fs = require('node:fs/promises');
const { resolve } = require('node:path');
const { chromium } = require('@playwright/test');

const base = 'http://127.0.0.1:8090';
const jobPath = '/generate/prompt-assistant/jobs';
const id = randomUUID().replaceAll('-', '');
const model = 'huihui_ai/gemma-4-abliterated:31b';
const login = process.env.H3_MOTION_ASSISTANT_USER;
const password = process.env.RELAY_SMOKE_PASSWORD;
delete process.env.RELAY_SMOKE_PASSWORD;
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

async function main() {
  assert.match(login, /^qa-h3-motion-[a-f0-9]{12}$/);
  assert.ok(password);
  const output = resolve(__dirname, '../artifacts/qa/private-backup/h3-motion-benchmark-20261124/assistant-prompt.json');
  try { await fs.access(output); throw Error('Assistant receipt already exists; did not enqueue a new job'); }
  catch (error) { if (error.code !== 'ENOENT') throw error; }

  const browser = await chromium.launch({ channel: 'chrome' });
  let state;
  try {
    const context = await browser.newContext({ serviceWorkers: 'block' });
    const headers = { Origin: base };
    const auth = await context.request.post(base + '/login', { headers, form: { login, password }, maxRedirects: 0 });
    assert.ok([302, 303].includes(auth.status()), 'QA account login failed');
    const page = await context.newPage();
    await page.route('**/*', route => {
      const req = route.request(), url = new URL(req.url());
      return req.method() === 'GET' && url.href === base + '/generate' ? route.continue() : route.abort();
    });
    assert.equal((await page.goto(base + '/generate')).status(), 200);
    const csrf = await page.locator('#generation-form input[name="csrf"]').inputValue({ timeout: 8000 });
    await page.close();
    const url = base + jobPath + '?id=' + id;
    const original = 'Write a compact English video prompt for a vertical five-second motion-transfer quality test. One adult performer in a plain charcoal rehearsal outfit in a quiet neutral studio with soft, even light. One static full-body shot, with hands and feet in the frame, no cuts, no speech or music. A separate identity photo will provide the appearance, and a separate motion track will provide the exact actions, direction, transitions, timing and pauses. Do not invent choreography, appearance, camera motion, or wardrobe details. Refer to both conditions in ordinary words without numbered media tags; the same scene prompt must work with either RGB reference or a pose track.';
    try {
      const submitted = await context.request.post(base + jobPath, { headers, form: {
        csrf, request_id: id, template_id: 'minimax-h3-video', generation_workflow: 'minimax-h3-video',
        assistant_template: 'minimax-h3-ref2va', assistant_model: 'gemma-31b', assistant_think: 'false',
        video_mode: 'references', video_duration_seconds: '5', prompt: original,
      }, timeout: 25000 });
      assert.equal(submitted.status(), 202, 'Gateway did not admit the assistant request');
      const deadline = Date.now() + 9 * 60000;
      while (Date.now() < deadline) {
        const result = await context.request.get(url, { timeout: 10000 }).catch(() => null);
        if (result?.ok()) {
          const job = await result.json();
          assert.equal(job.id, id);
          if (state !== job.state) { state = job.state; console.log('Assistant: ' + state); }
          if (state === 'completed') {
            const prompt = job.result?.prompt?.trim();
            assert.equal(job.result?.model, model, 'Unexpected assistant model');
            assert.ok(prompt?.length >= 50 && prompt.length <= 4000 && prompt !== original && !/<\s*(?:video|picture|audio)\b/i.test(prompt),
              'Assistant response is not a common scene prompt');
            await fs.writeFile(output, JSON.stringify({ assistant_job_id: id, assistant_model: model, prompt }), { flag: 'wx', mode: 0o600 });
            return;
          }
          assert.ok(state !== 'failed' && state !== 'cancelled', 'Assistant did not complete');
        }
        await sleep(2500);
      }
      throw Error('Assistant timed out');
    } finally {
      if (!['completed', 'failed', 'cancelled'].includes(state)) {
        await context.request.post(base + jobPath + '/cancel', { headers, form: { id, csrf }, timeout: 10000 }).catch(() => {});
      }
    }
  } finally { await browser.close(); }
}

main().catch(error => { console.error(error.message); process.exitCode = 1; });
