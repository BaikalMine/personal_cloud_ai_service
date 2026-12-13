const { test, expect } = require('@playwright/test');
const AxeBuilder = require('@axe-core/playwright').default;
const { settlePage, assertNoViewportOverflow } = require('./helpers.cjs');
const version = 'b'.repeat(64);
const running = { available: true, running: true, ready: true, pid: 42, version, state: 'ready' };
const stopped = { available: true, running: false, ready: false, version: 'stopped', state: 'stopped' };
async function open(page, initial = running, behavior) {
  const writes = []; let state = initial;
  await page.route('**/admin/services/comfyui/runtime**', async route => {
    const req = route.request();
    if (req.method() === 'POST') {
      const body = req.postDataJSON(); writes.push(body);
      if (behavior) return behavior(route, body, value => { state = value; });
      state = body.action === 'stop' ? stopped : running;
      return route.fulfill({ json: { ...state, receipt: { id: body.id, action: body.action, state: 'completed' } } });
    }
    return route.fulfill({ json: { ...state, command_until: new Date(Date.now() + 25000).toISOString() } });
  });
  await page.goto('/preview/service'); await settlePage(page);
  await expect(page.locator('[data-runtime-state]')).toHaveText(initial.state === 'ready' ? 'Работает' : initial.state === 'stopped' ? 'Остановлен' : 'Запускается или не отвечает');
  return { writes, set: value => { state = value; } };
}
test('runtime controls layout and accessibility', async ({ page }, info) => {
  await open(page);
  await expect(page.locator('[data-runtime-action=start]')).toBeDisabled();
  await expect(page.locator('[data-runtime-action=restart]')).toBeEnabled();
  await assertNoViewportOverflow(page, 'runtime');
  const report = await new AxeBuilder({ page }).include('[data-comfy-runtime]').analyze();
  expect(report.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
  await page.screenshot({ path: info.outputPath('comfy-runtime.png'), fullPage: true, animations: 'disabled' });
});
test('restart requires confirmation, cancellation writes nothing, and one POST', async ({ page }) => {
  const fixture = await open(page);
  await page.locator('[data-runtime-action=restart]').click();
  await expect(page.locator('[data-runtime-confirm]')).toBeVisible();
  await expect(page.locator('[data-runtime-cancel]')).toBeFocused();
  await page.locator('[data-runtime-cancel]').click(); expect(fixture.writes).toHaveLength(0);
  await page.locator('[data-runtime-action=restart]').click();
  await page.locator('[data-runtime-submit]').click();
  await expect(page.locator('[data-runtime-message]')).toHaveText('ComfyUI готов.');
  expect(fixture.writes).toHaveLength(1); expect(fixture.writes[0]).toMatchObject({ action: 'restart', version, force: false });
});
test('unresponsive process requires explicit force', async ({ page }) => {
  const fixture = await open(page, { ...running, ready: false, state: 'starting_or_unresponsive' });
  await page.locator('[data-runtime-action=stop]').click();
  await expect(page.locator('[data-runtime-submit]')).toBeDisabled();
  await page.locator('[data-runtime-force]').check();
  await page.locator('[data-runtime-submit]').click();
  await expect(page.locator('[data-runtime-state]')).toHaveText('Остановлен');
  expect(fixture.writes[0].force).toBe(true);
});
test('busy jobs do not replay and restore usable controls', async ({ page }) => {
  const fixture = await open(page, stopped, route => route.fulfill({ status: 409, json: { error: 'active_jobs' } }));
  await page.locator('[data-runtime-action=start]').click();
  await expect(page.locator('[data-runtime-message]')).toContainText('Есть активные задания');
  await expect(page.locator('[data-runtime-action=start]')).toBeEnabled();
  expect(fixture.writes).toHaveLength(1);
});
test('lost response recovers receipt without replay', async ({ page }) => {
  const fixture = await open(page, stopped, async (route, body, set) => {
    set({ ...running, receipt: { id: body.id, action: body.action, state: 'completed' } });
    await route.abort('failed');
  });
  await page.locator('[data-runtime-action=start]').click();
  await expect(page.locator('[data-runtime-message]')).toHaveText('ComfyUI готов.');
  expect(fixture.writes).toHaveLength(1);
});
test('unknown old command expires without locking the panel forever', async ({ page }) => {
  await page.addInitScript(() => sessionStorage.setItem('gateway:comfy-runtime:1', JSON.stringify({ id: 'a'.repeat(32), deadline: Date.now() - 1000 })));
  await open(page, { ...stopped, receipt: { id: 'a'.repeat(32), action: 'start', state: 'unconfirmed' } });
  await expect(page.locator('[data-runtime-message]')).toContainText('Срок её выполнения истёк');
  await expect(page.locator('[data-runtime-action=start]')).toBeEnabled();
});
