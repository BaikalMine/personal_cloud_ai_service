const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  try {
    for (const width of [390, 1280]) {
      const page = await browser.newPage({ viewport: { width, height: 844 }, locale: 'ru-RU', ignoreHTTPSErrors: true });
      let submissions = 0;
      page.on('request', req => { if (req.method() === 'POST' && req.url().includes('/api/session/prompt')) submissions++; });
      await page.goto(process.env.HARNESS_UI_TEST_URL || 'https://ai.neurodock.ru/harness/');
      await page.locator('body[data-gateway-harness]').waitFor();
      await page.waitForTimeout(1500);
      const welcome = page.getByRole('button', { name: /^(Продолжить|Continue)$/ });
      if (await welcome.isVisible()) await welcome.click();
      const editor = page.locator('[data-composer-input]');
      await editor.fill('first');
      await editor.press('Enter');
      await page.keyboard.type('second');
      await editor.press('Control+Enter');
      await page.keyboard.type('third');
      assert.match(await editor.innerText(), /first\s+second\s+third/);
      assert.equal(submissions, 0, `${width}: Enter must not submit`);
      await page.getByRole('button', { name: 'Отправить сообщение', exact: true }).click();
      await page.getByText('Harness file verification complete.', { exact: true }).waitFor({ timeout: 45000 });
      assert.equal(submissions, 1, `${width}: send button must submit`);
      await editor.fill('/goal Synthetic objective');
      await page.getByRole('button', { name: 'Отправить сообщение', exact: true }).click();
      await page.getByRole('button', { name: 'Изменить цель' }).waitFor({ timeout: 15000 });
      await page.getByRole('button', { name: 'Изменить цель' }).click();
      const goal = page.getByRole('textbox', { name: 'Описание цели' });
      await goal.fill('first goal');
      await goal.press('Enter');
      await page.keyboard.type('second goal');
      assert.equal(await goal.inputValue(), 'first goal\nsecond goal');
      assert.ok(await goal.isVisible(), `${width}: Enter must not save goal`);
      await page.screenshot({ path: `/qa/goal-multiline-${width}.png` });
      await page.getByRole('button', { name: 'Сохранить цель' }).click();
      await goal.waitFor({ state: 'hidden' });
      console.log(`${width}: message and goal multiline controls passed`);
      await page.close();
    }
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exit(1); });
