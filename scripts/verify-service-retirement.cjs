const { chromium, expect } = require('@playwright/test');
const fs = require('node:fs/promises');
const path = require('node:path');
const assert = require('node:assert/strict');

(async () => {
  const base = 'https://ai.neurodock.ru';
  const release = process.env.SERVICE_RETIREMENT_RELEASE;
  assert.match(release, /^[a-z0-9-]+$/);
  const folder = path.resolve(__dirname, '../artifacts/production-release-' + release);
  const browser = await chromium.launch({ headless: true });
  const report = [];
  try {
    for (const viewport of [{ width: 1280, height: 900 }, { width: 390, height: 844 }]) {
      const context = await browser.newContext({ viewport });
      await context.addCookies([{ name: 'gateway_session', value: process.env.GATEWAY_VERIFY_SESSION, url: base }]);
      try {
        const page = await context.newPage();
        const errors = [];
        page.on('pageerror', error => errors.push(error.message));
        await page.route('**/*', route => {
          const request = route.request(), url = new URL(request.url());
          if (url.origin !== base) return route.abort();
          if (!['GET', 'HEAD'].includes(request.method())) return route.fulfill({ status: 409, body: 'read-only verification' });
          if (url.pathname === '/generate/jobs') return route.fulfill({ contentType: 'application/json', body: '{"jobs":[],"has_more":false}' });
          if (url.pathname.includes('draft')) return route.fulfill({ status: 404, contentType: 'application/json', body: '{}' });
          return route.continue();
        });
        for (const screen of ['/app', '/generate']) {
          const response = await page.goto(base + screen, { waitUntil: 'networkidle' });
          assert.equal(response.status(), 200);
          await expect(page.locator('a[href="/comfyui/"], a[href="/openwebui/"], .service-card')).toHaveCount(0);
          await expect(page.locator('a[href="/harness/"]')).toHaveCount(1);
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1), false);
        }
        if (viewport.width < 600) await page.getByRole('button', { name: 'Открыть меню', exact: true }).click();
        await page.screenshot({ path: path.join(folder, `navigation-${viewport.width}.png`) });
        const paths = ['/comfyui', '/comfyui/', '/openwebui', '/openwebui/', '/api/config', '/prompt', '/ws', '/api/chat/completions'];
        for (const target of paths) {
          const response = await context.request.get(base + target, { maxRedirects: 0 });
          assert.equal(response.status(), 404, target);
        }
        const selector = await context.request.get(base + '/?gateway_service=openwebui', { maxRedirects: 0 });
        assert.equal(selector.status(), 302);
        assert.equal(selector.headers().location, '/app');
        const harness = await context.request.get(base + '/harness/', { maxRedirects: 0 });
        assert.equal(harness.status(), 200);
        const controls = await context.request.get(base + '/admin/services/comfyui');
        assert.equal(controls.status(), 200);
        const controlHTML = await controls.text();
        for (const action of ['start', 'restart', 'stop']) assert.ok(controlHTML.includes(`data-runtime-action="${action}"`));
        assert.ok(!controlHTML.includes('Открыть сервис'));
        assert.ok(!controlHTML.includes('/admin/services/openwebui'));
        const retiredAdmin = await context.request.get(base + '/admin/services/openwebui', { maxRedirects: 0 });
        assert.equal(retiredAdmin.status(), 404);
        const updates = await context.request.get(base + '/admin/updates');
        assert.equal(updates.status(), 200);
        assert.ok(!(await updates.text()).includes('value="openwebui"'));
        for (const screen of ['/admin/users?access=none', '/admin/invites?access=none']) {
          const response = await context.request.get(base + screen);
          assert.equal(response.status(), 200, 'Retired grants broke the no-access filter');
        }
        const ws = await page.evaluate(() => new Promise(resolve => {
          const socket = new WebSocket('wss://' + location.host + '/generate/ws');
          const timeout = setTimeout(() => { socket.close(); resolve(false); }, 10000);
          socket.onopen = () => { clearTimeout(timeout); socket.close(); resolve(true); };
          socket.onerror = () => { clearTimeout(timeout); socket.close(); resolve(false); };
        }));
        assert.equal(ws, true, 'Dedicated generation progress socket failed');
        assert.deepEqual(errors, []);
        report.push({ viewport, raw_service_links: 0, legacy_paths_not_found: paths.length, harness_status: harness.status(), generation_socket: 'connected', comfy_admin_controls: 'preserved', retired_admin_page: 404, retired_update_target: 'absent', browser_errors: errors.length, horizontal_overflow: false });
      } finally { await context.close(); }
    }
    await fs.writeFile(path.join(folder, 'verification-public.json'), JSON.stringify(report, null, 2));
    process.stdout.write(JSON.stringify(report) + '\n');
  } finally { await browser.close(); }
})().catch(error => { process.stderr.write(error.stack + '\n'); process.exitCode = 1; });
