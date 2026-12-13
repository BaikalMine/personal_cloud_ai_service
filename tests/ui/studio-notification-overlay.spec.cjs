const { test, expect } = require("@playwright/test");
const { settlePage } = require("./helpers.cjs");

test("task controls stay clickable above the generation dock", async ({ page }, info) => {
  const mobile = info.project.name === "mobile-390";
  const sizes = mobile ? [667, 714, 844] : [info.project.use.viewport.height];
  let readRequests = 0;
  const notices = Array.from({ length: 20 }, (_, index) => ({
    id: 900 + index, kind: "generation_completed", title: "Generation ready",
    message: "Krea2 / BSSDesirexKrea2_xINT8ConvrotFastest.safetensors",
    href: "/preview/generate?notification=" + index, read: false,
    created_at: "2026-09-19T18:57:00Z",
  }));
  await page.route("**/notifications?*", route => route.fulfill({ json: {
    notifications: notices, summary: { active_count: 0, unread_count: 20, revision: 1 },
    preferences: { in_app_enabled: true, success_enabled: true, browser_enabled: false },
  } }));
  await page.route("**/notifications/read", route => {
    readRequests += 1;
    return route.fulfill({ json: { ok: true } });
  });
  const receivesPointer = locator => locator.evaluate(element => {
    const rect = element.getBoundingClientRect();
    return element.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2));
  });
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.goto("/preview/generate");
    await settlePage(page);
    for (const height of sizes) {
      await page.setViewportSize({ width: info.project.use.viewport.width, height });
      for (const expanded of [false, true]) {
        await page.locator(".studio-summary").evaluate((element, open) => { element.open = open; }, expanded);
        await page.locator(".notification-trigger").click();
        await expect(page.locator(".notification-item")).toHaveCount(20);
        const footer = page.locator(".notification-panel-footer");
        const markRead = footer.locator("button");
        const settings = footer.locator("a");
        await expect.poll(() => receivesPointer(markRead)).toBe(true);
        await expect.poll(() => receivesPointer(settings)).toBe(true);
        const before = readRequests;
        await markRead.click();
        await expect.poll(() => readRequests).toBe(before + 1);
        await settings.click({ trial: true });
        await page.locator(".notification-list").evaluate(element => { element.scrollTop = element.scrollHeight; });
        await expect.poll(() => receivesPointer(page.locator(".notification-item").last())).toBe(true);
        await page.locator(".notification-item").last().click({ trial: true });
        await page.screenshot({ path: info.outputPath(`tasks-${theme}-${height}-${expanded}.jpg`), type: "jpeg", quality: 75 });
        await page.locator("[data-notification-close]").click();
        await expect(page.locator(".notification-panel")).toBeHidden();
        if (mobile) await expect.poll(() => receivesPointer(page.locator(".studio-summary > summary"))).toBe(true);
      }
    }
  }
});
