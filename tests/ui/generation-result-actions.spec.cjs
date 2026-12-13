const { test, expect } = require('@playwright/test');
const AxeBuilder = require('@axe-core/playwright').default;
const { settlePage, assertNoViewportOverflow } = require('./helpers.cjs');

async function queued(page, theme) {
  const state = { requestID: '', phase: 'submitting', auth: false, launches: 0, cancels: 0, reads: 0 };
  const response = () => ({ job_id: 'result-actions-job-0001', request_id: state.requestID, kind: 'single',
    state: state.phase, dispatch_waiting: state.phase === 'submitting',
    message: state.phase === 'failed' ? 'Не удалось выполнить генерацию. Параметры сохранены, можно повторить попытку.' : 'Подготавливаем задание к запуску' });
  await page.route('**/generate/preflight', route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.route('**/generate/run', route => {
    state.launches++;
    state.requestID = new URLSearchParams(route.request().postData()).get('client_request_id');
    return route.fulfill({ status: 202, json: response() });
  });
  await page.route('**/generate/submission?**', route => {
    state.reads++;
    return route.fulfill({ status: state.auth ? 401 : 200, json: state.auth ? { error: 'Войдите снова, чтобы проверить задачу.' } : response() });
  });
  await page.route('**/generate/jobs/cancel', route => {
    state.cancels++;
    return route.fulfill({ json: { cancelled: false, job: response() } });
  });
  await page.addInitScript(value => localStorage.setItem('ai_gateway_theme', value), theme);
  page.on('dialog', dialog => dialog.dismiss());
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('#positive-prompt').fill('A ceramic teapot in daylight.');
  await page.locator('#generation-submit').click();
  await expect(page.locator('#generation-result-title')).toHaveText('В очереди Gateway');
  return state;
}

async function layout(page, oneRow = true) {
  const actions = page.locator('#generation-result-actions');
  const boxes = await actions.locator('.button:visible').evaluateAll(nodes => nodes.map(node => {
    const r = node.getBoundingClientRect();
    return { x: r.x, y: r.y, width: r.width, height: r.height, right: r.right, bottom: r.bottom };
  }));
  for (const box of boxes) expect(box.height).toBeGreaterThanOrEqual(44);
  if (oneRow) expect(Math.max(...boxes.map(b => b.y)) - Math.min(...boxes.map(b => b.y))).toBeLessThan(2);
  for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
    const a = boxes[i], b = boxes[j];
    expect(a.right <= b.x + 1 || b.right <= a.x + 1 || a.bottom <= b.y + 1 || b.bottom <= a.y + 1).toBe(true);
  }
  await assertNoViewportOverflow(page, 'result actions');
}

for (const theme of ['dark', 'light']) test(`compact result actions and cancellation in ${theme}`, async ({ page }, info) => {
  const state = await queued(page, theme);
  const retry = page.locator('#generation-retry'), cancel = page.locator('#generation-cancel');
  await expect(retry).toHaveAccessibleName('Проверить состояние');
  await expect(retry).toHaveAttribute('title', 'Проверить состояние');
  expect((await retry.boundingBox()).width).toBe(44);
  await expect(cancel).toHaveText('Отменить');
  await expect(cancel).toHaveAccessibleName('Отменить генерацию');
  await expect(page.locator('#generation-open-task')).toHaveAccessibleName('Открыть задачу');
  await layout(page);
  expect((await page.locator('.studio-result-surface').boundingBox()).height).toBeLessThan(280);
  await page.locator('#generation-result').screenshot({ path: info.outputPath(`result-queued-${theme}.png`) });
  await page.screenshot({ path: info.outputPath(`page-queued-${theme}.png`) });
  await retry.focus();
  const reads = state.reads;
  await page.keyboard.press('Enter');
  await expect.poll(() => state.reads).toBeGreaterThan(reads);
  await cancel.click();
  await expect(cancel).toBeDisabled();
  await expect(cancel).toHaveText('Отменяем');
  await expect(cancel).toHaveAccessibleName('Отмена запрошена');
  await layout(page);
  await page.locator('#generation-result').screenshot({ path: info.outputPath(`result-cancelling-${theme}.png`) });
  const audit = await new AxeBuilder({ page }).include('#generation-result').analyze();
  expect(audit.violations.filter(v => ['serious', 'critical'].includes(v.impact))).toEqual([]);
  expect(state.launches).toBe(1);
  await expect.poll(() => state.cancels).toBeGreaterThan(0);
});

test('failed result restores a labelled retry and keeps details reachable', async ({ page }, info) => {
  const state = await queued(page, 'dark');
  state.phase = 'failed';
  await page.locator('#generation-retry').click();
  const retry = page.locator('#generation-retry');
  await expect(retry).toHaveAccessibleName('Повторить');
  await expect(retry).toHaveText('Повторить');
  await expect(retry).not.toHaveClass(/is-status-check/);
  await expect(page.locator('#generation-cancel')).toBeHidden();
  await layout(page);
  await page.locator('#generation-result').screenshot({ path: info.outputPath('result-failed.png') });
  await expect(page.locator('#generation-open-task')).toHaveAttribute('href', /generation%3Aresult-actions-job-0001/);
  expect(state.launches).toBe(1);
});

test('320px queue and authentication recovery keep every action reachable', async ({ page }, info) => {
  await page.setViewportSize({ width: 320, height: 740 });
  const state = await queued(page, 'dark');
  await layout(page);
  await page.locator('#generation-result').screenshot({ path: info.outputPath('result-320.png') });
  state.auth = true;
  await page.locator('#generation-retry').click();
  await expect(page.locator('#generation-login')).toBeVisible();
  await expect(page.locator('#generation-cancel')).toBeDisabled();
  await layout(page, false);
  await page.locator('#generation-result').screenshot({ path: info.outputPath('result-auth-320.png') });
  expect(state.launches).toBe(1);
});
