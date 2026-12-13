const { test, expect, firefox, webkit } = require("@playwright/test");
const { assertNoViewportOverflow } = require("./helpers.cjs");

for (const [name, engine] of [["firefox", firefox], ["webkit", webkit]]) {
  test(`${name} GPU snapshot recovery in desktop and mobile inspectors`, async ({ baseURL }, info) => {
    test.skip(info.project.name !== "desktop-1440", "browser engine matrix runs once");
    test.setTimeout(60000);
    const browser = await engine.launch();
    try {
      for (const viewport of [{ width: 1440, height: 900 }, { width: 390, height: 844 }]) {
        for (const colorScheme of ["light", "dark"]) {
          const context = await browser.newContext({ baseURL, viewport, colorScheme, locale: "ru-RU", timezoneId: "Europe/Moscow", reducedMotion: "reduce" });
          const page = await context.newPage(), errors = [];
          page.on("pageerror", error => errors.push(error.message));
          await page.addInitScript(() => {
            window.EventSource = class extends EventTarget { close() {} };
          });
          let failed = false;
          await page.route("**/api/tasks/gpu?kind=generation&id=task-video-queued", route => failed
            ? route.fulfill({ status: 503, json: { error: "fixture" } })
            : route.fulfill({ json: { kind: "generation", id: "task-video-queued", gpu: { code: "external_work", position: 4, snapshot_at: new Date().toISOString() } } }));
          await page.goto("/preview/tasks");
          await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 11");
          const row = page.locator('[data-task-key="generation:task-video-queued"]');
          await row.click();
          await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 2");
          await page.locator("[data-task-gpu-refresh]").click();
          await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 4");
          await expect(page.locator("[data-task-gpu-message]")).toHaveText("GPU занят внешней задачей.");
          failed = true;
          await page.locator("[data-task-gpu-refresh]").click();
          await expect(page.locator("[data-task-gpu-message]")).toContainText("Не удалось обновить");
          await expect(page.locator("[data-task-gpu-position]")).toBeHidden();
          await expect(page.locator(".task-detail-state")).toContainText("Ожидание ресурсов");
          await assertNoViewportOverflow(page, `${name} ${colorScheme} GPU recovery`);
          const actions = await page.locator("[data-task-actions]").boundingBox();
          expect(actions.y + actions.height).toBeLessThanOrEqual(viewport.height);
          await page.screenshot({ path: info.outputPath(`gpu-${name}-${viewport.width}-${colorScheme}.png`) });
          failed = false;
          await page.locator("[data-task-gpu-refresh]").click();
          await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 4");
          await expect(page.locator("[data-task-gpu-refresh]")).toBeFocused();
          await page.keyboard.press("Escape");
          await expect(page.locator("[data-task-inspector]")).not.toHaveAttribute("open", "");
          await expect(row).toBeFocused();
          expect(errors).toEqual([]);
          await context.close();
        }
      }
    } finally { await browser.close(); }
  });
}
