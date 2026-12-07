const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  try {
    for (const width of [390, 1280]) {
      const page = await browser.newPage({ viewport: { width, height: 844 }, locale: 'ru-RU' });
      let sent = 0;
      page.on('request', req => { if (req.method() === 'POST' && req.url().includes('/api/session/prompt')) sent++; });
      await page.goto('http://127.0.0.1:8096/harness/', { waitUntil: 'domcontentloaded' });
      await page.locator('body[data-gateway-harness]').waitFor();
      await page.waitForTimeout(1200);
      const welcome = page.getByRole('button', { name: /^(Продолжить|Continue)$/ });
      if (await welcome.isVisible()) await welcome.click();
      assert.match(await page.locator('body').innerText(), /Загруженные файлы хранятся 24 часа/);
      await page.screenshot({ path: '/qa/users-before-workspace.png' });
      await page.getByRole('button', { name: /Выбрать рабочую папку/ }).first().click();
      await page.waitForTimeout(300);
      await page.screenshot({ path: '/qa/users-workspace-menu.png' });
      await page.getByText('Добавить рабочую папку…').click();
      await page.waitForTimeout(500);
      await page.screenshot({ path: '/qa/users-workspace-dialog.png' });
      await page.getByRole('button', { name: 'Open', exact: true }).click();
      await page.waitForTimeout(3000);
      await page.screenshot({ path: '/qa/users-workspace-after.png' });
      await page.locator('[data-composer-input][contenteditable="true"]').waitFor({ timeout: 15000 });
      const editor = page.locator('[data-composer-input]');
      await editor.fill('first');
      await editor.press('Enter');
      await page.keyboard.type('second');
      await editor.press('Control+Enter');
      await page.keyboard.type('third');
      assert.match(await editor.innerText(), /first\s+second\s+third/);
      assert.equal(sent, 0, `${width}: Enter must not send`);
      await page.getByRole('button', { name: 'Отправить сообщение', exact: true }).click();
      try { await page.getByText('Synthetic response complete.', { exact: true }).waitFor({ timeout: 25000 }); }
      catch (error) { await page.screenshot({ path: '/qa/users-model-error.png' }); throw error; }
      assert.equal(sent, 1, `${width}: send button must send`);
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
      await page.getByRole('button', { name: 'Сохранить цель' }).click();
      await goal.waitFor({ state: 'hidden' });
      console.log(`${width}: user Harness message, goal and retention notice passed`);
      await page.close();
    }
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exit(1); });
