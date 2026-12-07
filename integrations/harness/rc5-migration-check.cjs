const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');

(async () => {
  const seed = process.env.MIGRATION_PHASE === 'seed';
  const statePath = process.env.MIGRATION_STATE_PATH || '/qa/rc5-migration-synthetic.json';
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  try {
    const state = seed ? null : JSON.parse(await fs.readFile(statePath, 'utf8'));
    const context = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'ru-RU', ignoreHTTPSErrors: true, ...(state ? { storageState: state.storage } : {}) });
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.goto(state?.url || process.env.HARNESS_UI_TEST_URL);
    await page.locator('body[data-gateway-harness]').waitFor();
    await page.waitForTimeout(2000);
    const welcome = page.getByRole('button', { name: /^(Продолжить|Continue)$/ });
    if (await welcome.isVisible()) await welcome.click();
    if (seed) {
      await page.locator('input[type=file]').setInputFiles({ name: 'migration-fixture.txt', mimeType: 'text/plain', buffer: Buffer.from('Synthetic fixture.') });
      await page.getByRole('button', { name: 'Удалить файл migration-fixture.txt', exact: true }).waitFor();
      await page.locator('[data-composer-input]').fill('Synthetic migration marker 86420');
      await page.getByRole('button', { name: 'Отправить сообщение', exact: true }).click();
      await page.getByText('Harness file verification complete.', { exact: true }).waitFor({ timeout: 45000 });
      await fs.writeFile(statePath, JSON.stringify({ url: page.url(), storage: await context.storageState() }));
      console.log('Synthetic baseline profile and session created');
    } else {
      await page.getByText('Synthetic migration marker 86420', { exact: true }).last().waitFor({ timeout: 30000 });
      await page.getByText('Harness file verification complete.', { exact: true }).waitFor();
      await page.getByText('migration-fixture.txt', { exact: true }).first().waitFor();
      assert.equal(await page.locator('html').getAttribute('lang'), 'ru');
      assert.deepEqual(errors, []);
      console.log('PASS: upgraded Harness opened the baseline synthetic session with history, attachment and Russian locale');
    }
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exit(1); });
