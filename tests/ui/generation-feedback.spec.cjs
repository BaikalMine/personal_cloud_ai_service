const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow, openStudioOptions } = require("./helpers.cjs");
const hold = () => { let release; return { promise: new Promise(resolve => { release = resolve; }), release: () => release() }; };
const recipe = (id = 1) => ({ id, name: `Settings ${id}`, values: { template_id: "text-to-image", positive_prompt: "A portrait in natural light" } });
async function open(page) {
  await installPreviewClock(page);
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect(page.locator("#positive-prompt")).toBeVisible();
}
async function saved(page) { await openStudioOptions(page, "saving"); }
test.beforeEach(async ({ page }) => page.on("dialog", dialog => dialog.type() === "beforeunload" ? dialog.accept() : dialog.dismiss()));

for (const colorScheme of ["dark", "light"]) test.describe(colorScheme, () => {
  test.use({ colorScheme });

  test("failed recipe read retains selection, clears busy state and supports keyboard retry", async ({ page }, info) => {
    let failed = false, reads = 0;
    await page.route("**/generate/recipes", route => {
      reads++;
      return route.fulfill({ status: failed ? 503 : 200, json: failed ? { error: "Наборы временно недоступны." } : { recipes: [recipe()] } });
    });
    await open(page); await saved(page);
    await page.locator("#generation-recipe-select").selectOption("1");
    failed = true; await page.locator("#generation-recipe-refresh").click();
    await expect(page.locator("#generation-recipe-feedback")).toContainText("Наборы временно недоступны.");
    await expect(page.locator("#generation-recipe-select")).toHaveValue("1");
    await expect(page.locator("#generation-recipe-apply")).toBeEnabled();
    await expect(page.locator("#generation-recipe-refresh")).toHaveAttribute("aria-busy", "false");
    await assertNoViewportOverflow(page, "saved settings read error");
    const audit = await new AxeBuilder({ page }).analyze();
    expect(audit.violations.filter(item => ["serious", "critical"].includes(item.impact))).toEqual([]);
    await page.locator("#generation-recipe-feedback").scrollIntoViewIfNeeded();
    await page.screenshot({ path: info.outputPath("recipe-read-error.png") });
    failed = false; await page.locator("#generation-recipe-refresh").focus(); await page.keyboard.press("Enter");
    await expect(page.locator("#generation-recipe-feedback")).toBeHidden();
    await expect(page.locator("#generation-recipe-select")).toHaveValue("1");
    expect(reads).toBe(3);
  });

  test("saved recipe uses its acknowledgement once and preserves a newly edited name", async ({ page }) => {
    const pending = hold(); let posts = 0, reads = 0;
    await page.route("**/generate/recipes", async route => {
      if (route.request().method() === "GET") { reads++; return route.fulfill({ json: { recipes: [recipe()] } }); }
      posts++; await pending.promise;
      return route.fulfill({ json: { recipe: recipe(2) } });
    });
    await open(page); await saved(page);
    await page.locator("#generation-recipe-name").fill("First settings");
    await page.locator("#generation-recipe-save").click();
    await expect.poll(() => posts).toBe(1);
    await expect(page.locator("#generation-recipe-save")).toBeDisabled();
    await expect(page.locator("#generation-recipe-save")).toHaveAttribute("aria-busy", "true");
    await page.locator("#generation-recipe-name").fill("Next settings");
    pending.release();
    await expect(page.locator("#generation-recipe-state")).toContainText("Набор сохранён");
    await expect(page.locator("#generation-recipe-name")).toHaveValue("Next settings");
    await expect(page.locator("#generation-recipe-select")).toHaveValue("2");
    expect(posts).toBe(1); expect(reads).toBe(1);
  });

  test("unknown recipe write requires a read and never automatically repeats the write", async ({ page }) => {
    let posts = 0;
    await page.route("**/generate/recipes", route => {
      if (route.request().method() === "GET") return route.fulfill({ json: { recipes: [recipe()] } });
      posts++; return route.abort("failed");
    });
    await open(page); await saved(page);
    await page.locator("#generation-recipe-name").fill("Unconfirmed settings");
    await page.locator("#generation-recipe-save").click();
    await expect(page.locator("#generation-recipe-state")).toContainText("Обновите список");
    await expect(page.locator("#generation-recipe-save")).toBeDisabled();
    await page.locator("#generation-recipe-refresh").click();
    await expect(page.locator("#generation-recipe-save")).toBeEnabled();
    expect(posts).toBe(1);
  });

  test("recipe access loss clears private options and keeps the sign-in action available", async ({ page }, info) => {
    let status = 200, reads = 0;
    await page.route("**/generate/recipes", route => { reads++; return route.fulfill({ status, json: { recipes: [recipe()] } }); });
    await open(page); await saved(page);
    await page.locator("#generation-recipe-select").selectOption("1");
    status = 401; await page.locator("#generation-recipe-refresh").click();
    await expect(page.locator("#generation-recipe-login")).toBeVisible();
    await expect(page.locator("#generation-recipe-select option")).toHaveCount(1);
    await expect(page.locator("#generation-recipe-save")).toBeDisabled();
    await page.evaluate(() => {
      window.dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true }));
      window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }));
    });
    await expect(page.locator("#generation-recipe-login")).toBeVisible();
    expect(reads).toBe(2);
    await assertNoViewportOverflow(page, "saved settings access loss");
    await page.locator("#generation-recipe-login").focus();
    await page.screenshot({ path: info.outputPath("recipe-access-loss.png") });
  });

  test("preflight rejects a reply for an edited prompt and allows an explicit new check", async ({ page }) => {
    const pending = hold(); let calls = 0;
    await page.route("**/generate/preflight", async route => {
      calls++; if (calls === 1) await pending.promise;
      return route.fulfill({ json: { ok: true, checks: [{ level: "ok", label: "Параметры", message: "Проверены" }] } });
    });
    await open(page);
    await page.locator("#positive-prompt").fill("Original portrait");
    await page.locator("#generation-preflight-button").click();
    await expect.poll(() => calls).toBe(1);
    await expect(page.locator("#generation-preflight-button")).toHaveAttribute("aria-busy", "true");
    await page.locator("#positive-prompt").fill("Edited portrait"); pending.release();
    await expect(page.locator("#generation-preflight")).toContainText("Настройки изменились");
    await expect(page.locator("#generation-preflight-button")).toBeEnabled();
    await page.locator("#generation-preflight-button").click();
    await expect(page.locator("#generation-preflight")).toContainText("Проверены");
    expect(calls).toBe(2);
  });

  test("gallery close fences a late list, then a new open reads fresh images", async ({ page }) => {
    const pending = hold(); let reads = 0;
    await page.route("**/generate/library/images", async route => {
      const first = ++reads === 1; if (first) await pending.promise;
      return route.fulfill({ json: { images: [{ id: first ? 1 : 2, filename: first ? "old.jpg" : "fresh.jpg", url: "/preview/studio-result.jpg", expires_unix: 2000000000000 }] } }).catch(() => {});
    });
    await open(page);
    await page.locator('[data-workflow-id="image-to-image"]').click();
    const trigger = page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]');
    await trigger.click(); await expect.poll(() => reads).toBe(1);
    await page.locator(".generation-image-picker-close").click();
    await expect(trigger).toBeFocused();
    await trigger.click(); await expect.poll(() => reads).toBe(2);
    await expect(page.getByRole("button", { name: "Выбрать fresh.jpg", exact: true })).toBeVisible();
    pending.release();
    await expect(page.getByRole("button", { name: "Выбрать old.jpg", exact: true })).toHaveCount(0);
    await page.getByRole("button", { name: "Выбрать fresh.jpg", exact: true }).click();
    await expect(page.locator('[data-image-slot="1"] [data-image-name]')).toHaveText("fresh.jpg");
  });

  test("catalog failure offers retry without erasing the current editor", async ({ page }) => {
    let failed = true, reads = 0;
    await page.route("**/generate/capabilities", async route => {
      reads++;
      if (failed) return route.fulfill({ status: 503, json: { error: "Модели временно не обновлены." } });
      return route.continue();
    });
    await open(page);
    await expect(page.locator("#generation-capabilities-feedback")).toContainText("Модели временно не обновлены.");
    await page.locator("#positive-prompt").fill("Keep this description");
    const selected = await page.locator("#generation-model").inputValue();
    failed = false; await page.locator("#generation-capabilities-refresh").click();
    await expect(page.locator("#generation-capabilities-feedback")).toBeHidden();
    await expect(page.locator("#positive-prompt")).toHaveValue("Keep this description");
    await expect(page.locator("#generation-model")).toHaveValue(selected);
    expect(reads).toBe(2);
  });

  test("queue errors remove stale estimates and an explicit retry restores confirmed facts", async ({ page }) => {
    let failed = true;
    await page.route("**/generate/queue", route => route.fulfill({ status: failed ? 503 : 200, json: failed
      ? { error: "Очередь временно недоступна." }
      : { running: 1, pending: 2, average_task_seconds: 40, estimated_wait_seconds: 80 } }));
    await open(page);
    if (page.viewportSize().width < 900) await page.locator("#studio-result-tab").click();
    await page.locator(".studio-server > summary").click();
    await expect(page.locator("#generation-queue-feedback")).toContainText("Очередь временно недоступна.");
    await expect(page.locator("#generation-queue")).toBeHidden();
    await expect(page.locator("[data-comfy-generation]")).toHaveAttribute("data-generation-average-seconds", "0");
    failed = false; await page.locator("#generation-queue-refresh").click();
    await expect(page.locator("#generation-queue-feedback")).toBeHidden();
    await expect(page.locator("#generation-queue-details")).toContainText("В очереди: 2");
    await expect(page.locator("[data-comfy-generation]")).toHaveAttribute("data-generation-average-seconds", "40");
  });

  test("page departure fences a pending preflight and return does not repeat its POST", async ({ page }) => {
    const pending = hold(); let posts = 0;
    await page.route("**/generate/preflight", async route => {
      posts++; if (posts === 1) await pending.promise;
      return route.fulfill({ json: { ok: true, checks: [{ level: "ok", label: "Параметры", message: "Current check" }] } }).catch(() => {});
    });
    await open(page); await page.locator("#positive-prompt").fill("Check this portrait");
    await page.locator("#generation-preflight-button").click(); await expect.poll(() => posts).toBe(1);
    await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true })));
    await expect(page.locator("#generation-preflight-button")).toBeDisabled();
    pending.release();
    await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })));
    await expect(page.locator("#generation-preflight-button")).toBeEnabled();
    await expect(page.locator("#generation-preflight")).not.toContainText("Current check");
    expect(posts).toBe(1);
    await page.locator("#generation-preflight-button").click();
    await expect(page.locator("#generation-preflight")).toContainText("Current check");
    expect(posts).toBe(2);
  });

  test("interrupted result transfer preserves its source until the resumed read succeeds", async ({ page }) => {
    const pending = hold(); let reads = 0;
    await installPreviewClock(page);
    await page.route("**/generate/library/images?media=201", async route => {
      if (++reads === 1) await pending.promise;
      return route.fulfill({ json: { media_id: "201", images: [{ id: 201, url: "/preview/studio-result.jpg", filename: "resumed.jpg", expires_unix: 2000000000000 }] } }).catch(() => {});
    });
    await page.goto("/preview/generate?template=image-to-image&workflow=photoflow-krea2-edit&media=201&slot=1");
    await expect.poll(() => reads).toBe(1);
    await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true })));
    await expect(page).toHaveURL(/media=201/);
    pending.release();
    await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })));
    await expect.poll(() => reads).toBe(2);
    await expect(page.locator('[data-image-slot="1"] [data-image-name]')).toHaveText("resumed.jpg");
    await expect(page).not.toHaveURL(/media=201/);
  });
});
