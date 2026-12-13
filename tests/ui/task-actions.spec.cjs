const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");
const key = "generation:task-video-queued";
const action = id => `[data-task-row-key="${id}"] [data-task-row-action]`;
const sourceURL = "**/api/tasks/detail?kind=generation&id=task-video-queued";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => { sessionStorage.clear(); window.EventSource = class extends EventTarget { close() {} }; });
  page.on("pageerror", error => { throw error; });
});

test("nearest row actions fit both themes and keep independent keyboard targets", async ({ page }, info) => {
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.goto("/preview/tasks");
    const next = page.locator(action(key));
    await expect(next).toHaveAttribute("title", "Отменить задачу");
    await expect(page.locator(action("generation:task-image-completed"))).toHaveAttribute("title", "Использовать параметры");
    await expect(page.locator(action("lora_training:task-training-completed"))).toHaveAttribute("title", "Скачать LoRA");
    await expect(page.locator(action("generation:task-cancellation-pending"))).toHaveAttribute("title", "Смотреть статус");
    await expect(page.locator(".task-row button, .task-row a")).toHaveCount(0);
    await page.locator(`[data-task-key="${key}"]`).focus();
    await page.keyboard.press("Tab"); await expect(next).toBeFocused();
    const box = await next.boundingBox(); expect(box.width).toBe(44); expect(box.height).toBe(44);
    await assertNoViewportOverflow(page, "task row actions");
    const issues = (await new AxeBuilder({ page }).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
    expect(issues).toEqual([]);
    await page.locator(action("generation:task-image-completed")).scrollIntoViewIfNeeded();
    await page.screenshot({ path: info.outputPath(`task-row-actions-${theme}.png`) });
  }
});

test("row cancellation reloads the source and waits for explicit confirmation", async ({ page }) => {
  let details = 0, cancels = 0;
  page.on("request", request => { if (request.url().includes("/api/tasks/detail?kind=generation&id=task-video-queued")) details++; });
  await page.route("**/generate/jobs/cancel", async route => {
    cancels++;
    const data = new URLSearchParams(route.request().postData());
    expect(data.get("job_id")).toBe("task-video-queued"); expect(data.get("csrf")).toBeTruthy();
    await route.fulfill({ json: { cancelled: false } });
  });
  await page.goto("/preview/tasks");
  await page.locator(action(key)).click();
  await expect(page.locator("[data-task-confirm]")).toBeVisible();
  expect(details).toBe(1); expect(cancels).toBe(0);
  await page.locator("[data-task-confirm-back]").click();
  await page.locator("[data-task-close]").click();
  await expect(page.locator(action(key))).toBeFocused();
  await page.locator(action(key)).click();
  await page.locator("[data-task-confirm-submit]").click();
  await expect.poll(() => cancels).toBe(1);
  await expect(page.locator("[data-task-action-notice]")).toContainText("Запрос отмены принят");
});

test("row actions remain reachable at 320px", async ({ page }, info) => {
  test.skip(info.project.name !== "mobile-390", "one narrow viewport check");
  await page.setViewportSize({ width: 320, height: 740 });
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.goto("/preview/tasks");
    const next = page.locator(action(key));
    await next.scrollIntoViewIfNeeded();
    const box = await next.boundingBox();
    expect(box.width).toBe(44); expect(box.height).toBe(44);
    await assertNoViewportOverflow(page, `320px row actions ${theme}`);
    await page.screenshot({ path: info.outputPath(`task-row-actions-320-${theme}.png`) });
    await next.click();
    await expect(page.locator("[data-task-confirm]")).toBeVisible();
    await assertNoViewportOverflow(page, `320px confirmation ${theme}`);
    await page.screenshot({ path: info.outputPath(`task-row-confirmation-320-${theme}.png`) });
    await page.locator("[data-task-confirm-back]").click();
    await page.locator("[data-task-close]").click();
    await expect(next).toBeFocused();
  }
});

test("a stale cancellation hint never submits against a completed source", async ({ page }) => {
  let posts = 0;
  page.on("request", request => { if (request.method() === "POST") posts++; });
  await page.route(sourceURL, async route => {
    const response = await route.fetch(), detail = await response.json();
    delete detail.cancel_url;
    detail.generation.job_state = detail.generation.state = "completed";
    detail.generation.cancellable = false;
    await route.fulfill({ json: detail });
  });
  await page.goto("/preview/tasks"); await page.locator(action(key)).click();
  await expect(page.locator("[data-task-action-notice]")).toContainText("Отмена больше недоступна");
  await expect(page.locator("[data-task-confirm]")).not.toBeVisible();
  await expect(page.locator(".task-detail-state")).toContainText("Готово");
  expect(posts).toBe(0);
});

test("closing a pending row action prevents its late reply from reopening confirmation", async ({ page }) => {
  let release, requested = 0;
  const pending = new Promise(resolve => { release = resolve; });
  await page.route(sourceURL, async route => { requested++; const response = await route.fetch(); await pending; await route.fulfill({ response }); });
  await page.goto("/preview/tasks"); await page.locator(action(key)).click();
  await expect.poll(() => requested).toBe(1);
  await page.locator("[data-task-close]").click(); release();
  await expect(page.locator(action(key))).toBeFocused();
  await expect(page.locator("[data-task-confirm]")).not.toBeVisible();
  await expect(page.locator("[data-task-inspector]")).not.toBeVisible();
});

test("revoked source access clears row actions and does not mutate", async ({ page }) => {
  let posts = 0;
  page.on("request", request => { if (request.method() === "POST") posts++; });
  await page.route(sourceURL, route => route.fulfill({ status: 403, json: { error: "Доступ изменился." } }));
  await page.goto("/preview/tasks"); await page.locator(action(key)).click();
  await expect(page.locator("[data-task-list] [data-task-row-action]")).toHaveCount(0);
  await expect(page.locator("[data-task-confirm]")).not.toBeVisible(); expect(posts).toBe(0);
});

test("missing saved input stays in the inspector with a recovery reason", async ({ page }) => {
  await page.route("**/api/tasks/detail?kind=generation&id=task-image-completed", async route => {
    const response = await route.fetch(), detail = await response.json();
    detail.generation.retryable = false; delete detail.edit_url;
    await route.fulfill({ json: detail });
  });
  await page.goto("/preview/tasks");
  await page.locator(action("generation:task-image-completed")).click();
  await expect(page.locator("[data-task-action-notice]")).toContainText("Параметры этой задачи больше недоступны");
  expect(new URL(page.url()).pathname).toBe("/preview/tasks");
});

test("training row download uses the current owner-scoped artifact route", async ({ page }) => {
  let posts = 0;
  page.on("request", request => { if (request.method() === "POST") posts++; });
  await page.goto("/preview/tasks");
  const download = page.waitForEvent("download");
  await page.locator(action("lora_training:task-training-completed")).click();
  const file = await download;
  expect(file.suggestedFilename()).toBe("fixture.safetensors");
  const stream = await file.createReadStream(), chunks = [];
  for await (const chunk of stream) chunks.push(chunk);
  expect(Buffer.concat(chunks).toString()).toBe("fixture-only");
  expect(posts).toBe(0);
});

test("an unavailable training artifact does not follow an old download hint", async ({ page }) => {
  let downloads = 0; page.on("download", () => downloads++);
  await page.route("**/api/tasks/detail?kind=lora_training&id=task-training-completed", async route => {
    const response = await route.fetch(), detail = await response.json();
    detail.training.can_download = false; delete detail.training.download_url;
    await route.fulfill({ json: detail });
  });
  await page.goto("/preview/tasks");
  await page.locator(action("lora_training:task-training-completed")).click();
  await expect(page.locator("[data-task-action-notice]")).toContainText("Файл LoRA сейчас недоступен");
  expect(downloads).toBe(0);
});
