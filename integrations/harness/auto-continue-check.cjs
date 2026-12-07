// Run only against the disposable Compose fixture network, never a real Harness.
const { chromium, expect } = require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');

const limit = Number(process.env.AUTO_CONTINUE_LIMIT);
if (!Number.isInteger(limit) || limit < 1 || limit > 18) {
  throw new Error('Set AUTO_CONTINUE_LIMIT to the expected number of continuation calls (1..18), excluding the initial call.');
}
const fixture = 'http://harness-fixture:3099';
const ui = 'http://gateway-fixture:3089/harness/';
const quietMs = 3000;

(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, locale: 'ru-RU' });
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const metrics = async () => {
    const result = await page.request.get(`${fixture}/metrics`);
    expect(result.ok()).toBeTruthy();
    const data = await result.json();
    expect(data.fixture).toBe('auto-continue-v1');
    return data.scenarios;
  };
  const composer = page.locator('[data-composer-input]');
  const send = page.getByRole('button', { name: 'Отправить сообщение', exact: true });
  const stop = page.getByRole('button', { name: 'Остановить ответ', exact: true });
  async function start(name) {
    await composer.fill(`auto-continue-fixture-${name}`);
    await send.click();
    await expect.poll(async () => (await metrics())[name].calls, { timeout: 30000 }).toBeGreaterThan(0);
  }
  async function stable(name, expected) {
    await page.waitForTimeout(quietMs);
    expect((await metrics())[name].calls, `${name}: calls after quiet period`).toBe(expected);
  }
  try {
    const initial = await metrics();
    for (const name of ['success', 'limit', 'cancel', 'duplicate', 'no-progress', 'tool']) expect(initial[name].calls, 'Use a fresh fixture').toBe(0);
    await page.goto(ui);
    await page.locator('body[data-gateway-harness]').waitFor();
    const welcome = page.getByRole('button', { name: /^(Продолжить|Continue)$/ });
    await welcome.waitFor({ state: 'visible', timeout: 1500 }).catch(() => {});
    if (await welcome.isVisible()) await welcome.click();
    await expect(composer).toHaveAttribute('contenteditable', 'true', { timeout: 20000 });

    await start('success');
    await expect.poll(async () => (await metrics()).success.calls, { timeout: 30000 }).toBe(2);
    await expect(page.getByText(/fixture-success-part-2/).first()).toBeVisible({ timeout: 30000 });
    await expect(send).toBeVisible({ timeout: 30000 });
    expect((await metrics()).success.replayed[1], 'continuation must include the truncated assistant text').toBe(true);
    await stable('success', 2);

    await start('limit');
    await expect.poll(async () => (await metrics()).limit.calls, { timeout: 60000 }).toBe(limit + 1);
    await expect(send).toBeVisible({ timeout: 30000 });
    await stable('limit', limit + 1);

    await start('duplicate');
    await expect.poll(async () => (await metrics()).duplicate.calls, { timeout: 30000 }).toBe(2);
    await expect(send).toBeVisible({ timeout: 30000 });
    await stable('duplicate', 2);

    await start('no-progress');
    await expect(send).toBeVisible({ timeout: 30000 });
    await stable('no-progress', 1);

    await start('tool');
    await expect.poll(async () => (await metrics()).tool.calls, { timeout: 30000 }).toBe(2);
    await expect(send).toBeVisible({ timeout: 30000 });
    await stable('tool', 2);

    await start('cancel');
    await expect.poll(async () => (await metrics()).cancel.calls, { timeout: 30000 }).toBe(2);
    await expect(stop).toBeVisible({ timeout: 10000 });
    await stop.click();
    await expect(send).toBeVisible({ timeout: 30000 });
    await expect.poll(async () => (await metrics()).cancel.disconnected, { timeout: 10000 }).toBeGreaterThan(0);
    await stable('cancel', 2);
    expect(errors).toEqual([]);
    console.log(`PASS: successful continuation, limit ${limit}, cancellation and bounded no-loop observation (${quietMs}ms).`);
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
