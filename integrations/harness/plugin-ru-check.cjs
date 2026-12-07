const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
(async () => {
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  try {
    const page = await browser.newPage({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, locale: 'ru-RU', ignoreHTTPSErrors: true });
    const errors = []; page.on('pageerror', error => errors.push(error.message));
    await page.goto(process.env.HARNESS_UI_TEST_URL);
    await page.locator('body[data-gateway-harness]').waitFor();
    await page.waitForTimeout(2000);
    const welcome = page.getByRole('button', { name: /^(Продолжить|Continue)$/ });
    if (await welcome.isVisible()) await welcome.click();
    await page.getByRole('button', { name: 'Открыть меню', exact: true }).click();
    const menu = page.locator('[data-gateway-harness-menu], body');
    console.log('MENU', (await menu.last().innerText()).slice(0, 500));
    const contextButton = page.getByRole('button', { name: /^(Анализ контекста|Context Insights)$/ });
    await contextButton.click();
    await page.getByText('Использовано токенов', { exact: true }).waitFor();
    await page.getByText('Последние 7 дней', { exact: true }).waitFor();
    const cost = await page.getByText(/Стоимость определена/).first().evaluate(node => ({ width: node.clientWidth, scroll: node.scrollWidth, whiteSpace: getComputedStyle(node).whiteSpace }));
    assert(cost.scroll <= cost.width + 1 && cost.whiteSpace === 'normal', `Cost text overflows: ${JSON.stringify(cost)}`);
    await page.screenshot({ path: '/qa/plugin-context-ru-mobile.png' });
    const layout = await page.evaluate(() => ({ width: innerWidth, scroll: document.documentElement.scrollWidth }));
    assert(layout.scroll <= layout.width + 1, `Horizontal overflow: ${JSON.stringify(layout)}`);
    await page.getByRole('button', { name: 'Открыть меню', exact: true }).first().click();
    await page.getByRole('button', { name: 'Меню аккаунта', exact: true }).click();
    await page.getByText('Настройки', { exact: true }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: 'Навыки', exact: true }).click();
    await dialog.getByText('Общие навыки', { exact: true }).waitFor();
    await dialog.getByText('Каталог навыков', { exact: true }).waitFor();
    for (const width of [360, 390, 430]) {
      await page.setViewportSize({ width, height: 844 });
      const tabs = await dialog.locator('.dssm-scope-tabs [role="tab"]').evaluateAll(nodes => nodes.map(node => {
        const box = node.getBoundingClientRect(); return { x: box.x, y: box.y, right: box.right, bottom: box.bottom, scroll: node.scrollWidth, width: node.clientWidth };
      }));
      assert.equal(tabs.length, 4);
      for (const tab of tabs) assert(tab.scroll <= tab.width + 1 && tab.x >= 0 && tab.right <= width + 1, `Clipped tab at ${width}px: ${JSON.stringify(tab)}`);
      for (let i = 0; i < tabs.length; i++) for (let j = i + 1; j < tabs.length; j++) {
        const a = tabs[i], b = tabs[j];
        assert(a.right <= b.x + 1 || b.right <= a.x + 1 || a.bottom <= b.y + 1 || b.bottom <= a.y + 1, `Overlapping tabs at ${width}px`);
      }
    }
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({ path: '/qa/plugin-skills-ru-mobile.png' });
    await dialog.getByRole('button', { name: 'Основные', exact: true }).click();
    await dialog.getByRole('button', { name: 'Русский', exact: true }).click();
    await page.getByRole('menuitem', { name: 'English', exact: true }).click();
    await dialog.getByRole('button', { name: 'Skills', exact: true }).click();
    await dialog.getByText('Global skills', { exact: true }).waitFor();
    await page.setViewportSize({ width: 1440, height: 900 });
    const desktop = await page.evaluate(() => ({ width: innerWidth, scroll: document.documentElement.scrollWidth }));
    assert(desktop.scroll <= desktop.width + 1, `Desktop horizontal overflow: ${JSON.stringify(desktop)}`);
    await page.screenshot({ path: '/qa/plugin-skills-en-desktop.png' });
    assert.deepEqual(errors, []);
    console.log('PASS: Russian plugin interfaces, mobile layout and English language switch');
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exit(1); });
