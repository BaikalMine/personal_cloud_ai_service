const { test, expect } = require("@playwright/test");
const { settlePage } = require("./helpers.cjs");

test("touch swipe above the mobile dock scrolls the document", async ({ page, browserName }, info) => {
  test.skip(browserName !== "chromium", "CDP touch input requires Chromium");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/preview/generate");
  await settlePage(page);
  const session = await page.context().newCDPSession(page);
  await session.send("Emulation.setTouchEmulationEnabled", { enabled: true });
  for (const height of [714, 844]) {
    await page.setViewportSize({ width: 390, height });
    for (const expanded of [false, true]) {
      for (const offset of [20, 80]) {
    await page.locator('.studio-summary').evaluate((element, open) => { element.open = open; }, expanded);
    // A previous synthetic swipe may still be coasting when the next case begins.
    await expect.poll(() => page.evaluate(async () => {
      window.scrollTo({ top: 0, behavior: 'instant' });
      await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
      return scrollY;
    })).toBe(0);
    const box = await page.locator('.generation-run-dock').boundingBox();
    const x = 195, y = box.y - offset;
    const hitDock = await page.evaluate(({ x, y }) => Boolean(document.elementFromPoint(x, y)?.closest('.generation-run-dock')), { x, y });
    expect(hitDock).toBe(false);
    await session.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y }] });
    for (let distance = 20; distance <= Math.min(160, y - 65); distance += 20) {
      await session.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x, y: y - distance }] });
    }
    await session.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await expect.poll(() => page.evaluate(() => scrollY)).toBeGreaterThan(50);
      }
    }
  }
  await page.setViewportSize({ width: 390, height: 714 });
  await page.locator('.studio-summary').evaluate(element => { element.open = false; });
  await page.locator('#generation-model').scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath('phone-marked-area.jpg'), type: 'jpeg', quality: 70 });
  await session.detach();
});

test("mobile create dock meets the bottom navigation without an empty gap", async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/preview/generate");
  await settlePage(page);
  const geometry = await page.evaluate(() => {
    const dock = document.querySelector(".generation-run-dock");
    const editor = document.querySelector(".studio-editor");
    const nav = document.querySelector(".workspace-mobile-nav");
    const rect = element => { const r = element.getBoundingClientRect(); return { top: r.top, bottom: r.bottom, height: r.height }; };
    return { dock: rect(dock), editor: rect(editor), nav: rect(nav), position: getComputedStyle(dock).position, viewport: innerHeight };
  });
  console.log(JSON.stringify(geometry));
  await page.screenshot({ path: info.outputPath("mobile-create-dock.jpg"), type: "jpeg", quality: 70 });
  expect(Math.abs(geometry.dock.bottom - geometry.nav.top)).toBeLessThanOrEqual(1);
  for (const height of [667, 932]) {
    await page.setViewportSize({ width: 390, height });
    await expect.poll(() => page.evaluate(() => Math.abs(document.querySelector('.generation-run-dock').getBoundingClientRect().bottom - document.querySelector('.workspace-mobile-nav').getBoundingClientRect().top))).toBeLessThanOrEqual(1);
  }
  await page.locator('.studio-summary > summary').click();
  await expect(page.locator('#studio-editor')).toHaveCSS('overflow-y', 'visible');
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await expect.poll(() => page.evaluate(() => {
    const dock = document.querySelector('.generation-run-dock').getBoundingClientRect();
    const fields = document.querySelector('#studio-editor').getBoundingClientRect();
    return fields.bottom <= dock.top;
  })).toBe(true);
  await page.evaluate(() => window.scrollTo(0, 0));
  const before = await page.evaluate(() => scrollY);
  const dockBox = await page.locator('.generation-run-dock').boundingBox();
  await page.mouse.move(20, dockBox.y - 20);
  await page.mouse.wheel(0, 250);
  await expect.poll(() => page.evaluate(() => scrollY)).toBeGreaterThan(before);
  await page.screenshot({ path: info.outputPath('mobile-dock-scroll.jpg'), type: 'jpeg', quality: 70 });
  await page.locator('[data-studio-tab="result"]').click();
  await expect(page.locator('.generation-run-dock')).toBeHidden();
  await page.locator('[data-studio-tab="configure"]').click();
  await expect(page.locator('.generation-run-dock')).toBeVisible();
  await page.locator('.generation-page').evaluate(element => element.classList.add('studio-keyboard-open'));
  await expect(page.locator('.generation-run-dock')).toHaveCSS('position', 'static');
});
