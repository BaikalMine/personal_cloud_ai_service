const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");

const selectedID = "task-video-queued";
const detailURL = `**/api/tasks/detail?kind=generation&id=${selectedID}`;
const gpuURL = `**/api/tasks/gpu?kind=generation&id=${selectedID}`;
const sample = (position = 1, code = "admission_pending") => ({ code, position, snapshot_at: new Date().toISOString() });
const reply = (gpu, kind = "generation", id = selectedID) => ({ kind, id, gpu });
const interactiveProjects = new Set(["mobile-390", "desktop-1440"]);
async function open(page, key = `generation:${selectedID}`) {
  await page.goto("/preview/tasks");
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 11");
  await page.locator(`[data-task-key="${key}"]`).click();
  await expect(page.locator("[data-task-inspector]")).not.toHaveAttribute("aria-busy", "true");
}
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    sessionStorage.clear();
    window.EventSource = class extends EventTarget { close() {} };
  });
});

test("GPU waiting state fits both themes without fake progress", async ({ page }, testInfo) => {
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await open(page);
    await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 2");
    await expect(page.locator("[data-task-gpu-message]")).toHaveText("GPU занят другой задачей.");
    await expect(page.locator("[data-task-gpu-time]")).toContainText("Последняя проверка:");
    await expect(page.locator("[data-task-gpu] progress, [data-task-gpu] [role=progressbar]")).toHaveCount(0);
    await expect(page.locator(".task-detail-state")).toContainText("Ожидание ресурсов");
    await assertNoViewportOverflow(page, `${theme} GPU inspector`);
    const actions = await page.locator("[data-task-actions]").boundingBox();
    expect(actions.y + actions.height).toBeLessThanOrEqual(page.viewportSize().height);
    await page.screenshot({ path: testInfo.outputPath(`task-gpu-${theme}.png`) });
    const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
    expect(violations).toEqual([]);
    await page.locator("[data-task-close]").click();
  }
});

test("GPU poll updates position with an unchanged task revision", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await page.clock.install();
  let gpuReads = 0, detailReads = 0, listReads = 0;
  page.on("request", request => {
    const url = new URL(request.url());
    if (url.pathname === "/api/tasks") listReads++;
    if (url.pathname === "/api/tasks/detail" && url.searchParams.get("id") === selectedID) detailReads++;
  });
  await page.route(gpuURL, route => { gpuReads++; return route.fulfill({ json: reply(sample()) }); });
  await open(page);
  const initialListReads = listReads, initialDetailReads = detailReads;
  await page.clock.runFor(5000);
  await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 1");
  expect(gpuReads).toBe(1);
  expect(listReads).toBe(initialListReads);
  expect(detailReads).toBe(initialDetailReads);
  await expect(page.locator(".task-detail-state")).toContainText("Ожидание ресурсов");
});

test("stale position is removed even while a slow request is still pending", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await page.clock.install();
  let release, gpuReads = 0;
  const held = new Promise(resolve => { release = resolve; });
  await page.route(gpuURL, async route => {
    gpuReads++;
    if (gpuReads === 1) await held;
    await route.fulfill({ json: reply({ ...sample(), snapshot_at: "2099-01-01T12:00:00Z" }) });
  });
  await open(page);
  await page.clock.runFor(5000);
  await expect.poll(() => gpuReads).toBe(1);
  await page.clock.runFor(10001);
  await expect(page.locator("[data-task-gpu-position]")).toBeHidden();
  await expect(page.locator("[data-task-gpu-message]")).toContainText("устарели");
  release();
  await expect(page.locator("[data-task-gpu]")).toHaveAttribute("aria-busy", "false");
  await expect(page.locator("[data-task-gpu]")).toHaveAttribute("data-fresh", "false");
  await expect(page.locator("[data-task-gpu-position]")).toBeHidden();
  await page.clock.runFor(5000);
  await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 1");
});

test("GPU error has retry and preserves confirmed task state", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  let failed = true;
  await page.route(gpuURL, route => failed ? route.fulfill({ status: 503, json: { error: "fixture" } }) : route.fulfill({ json: reply(sample(1, "executor_unconfirmed")) }));
  await open(page);
  await page.locator("[data-task-gpu-refresh]").click();
  await expect(page.locator("[data-task-gpu-message]")).toContainText("Не удалось обновить");
  await expect(page.locator("[data-task-gpu-position]")).toBeHidden();
  await expect(page.locator(".task-detail-state")).toContainText("Ожидание ресурсов");
  await expect(page.locator('[data-task-mutation="cancel"]')).toBeEnabled();
  failed = false;
  await page.locator("[data-task-gpu-refresh]").click();
  await expect(page.locator("[data-task-gpu-message]")).toContainText("Завершение выполнения");
  await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 1");
  await expect(page.locator("[data-task-gpu-refresh]")).toBeFocused();
});

test("GPU updates keep media nodes, disclosure and scroll in place", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await page.clock.install();
  await page.route("**/api/tasks/detail?kind=generation&id=task-image-completed", async route => {
    const response = await route.fetch();
    const detail = await response.json();
    detail.gpu = sample(0, "executor_unconfirmed");
    detail.generation.prompt = "Параметры сохранённого результата. ".repeat(40);
    await route.fulfill({ json: detail });
  });
  await page.route("**/api/tasks/gpu?kind=generation&id=task-image-completed", route => route.fulfill({ json: reply(sample(0, "executor_unconfirmed"), "generation", "task-image-completed") }));
  await open(page, "generation:task-image-completed");
  await expect.poll(() => page.locator("[data-task-detail-body] img").evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
  const scroll = await page.locator("[data-task-detail-body]").evaluate(body => {
    window.__gpuImageNode = body.querySelector("img");
    body.querySelector("details").open = true;
    body.scrollTop = 120;
    return body.scrollTop;
  });
  await page.locator("[data-task-close]").focus();
  const response = page.waitForResponse("**/api/tasks/gpu?kind=generation&id=task-image-completed");
  await page.clock.runFor(5000); await response;
  await expect(page.locator("[data-task-gpu]")).toHaveAttribute("aria-busy", "false");
  expect(await page.locator("[data-task-detail-body] img").evaluate(img => img === window.__gpuImageNode)).toBe(true);
  expect(await page.locator("[data-task-detail-body]").evaluate(body => body.scrollTop)).toBe(scroll);
  await expect(page.locator("[data-task-detail-body] details")).toHaveAttribute("open", "");
  await expect(page.locator("[data-task-close]")).toBeFocused();
});

test("page pause stops GPU reads and return refreshes the same selection", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await page.clock.install();
  let reads = 0;
  await page.route(gpuURL, route => { reads++; return route.fulfill({ json: reply(sample()) }); });
  await open(page);
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide")));
  await expect(page.locator("[data-task-gpu-position]")).toBeHidden();
  await page.clock.runFor(30000);
  expect(reads).toBe(0);
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow")));
  await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 1");
  await expect(page.locator("[data-task-detail-title]")).toHaveText("MiniMax H3 · Движение камеры");
});

test("late GPU response cannot replace another selected source", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await page.clock.install();
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route(gpuURL, async route => { await held; await route.fulfill({ json: reply(sample(99)) }).catch(() => {}); });
  await open(page);
  const requested = page.waitForRequest(gpuURL);
  await page.locator("[data-task-gpu-refresh]").click(); await requested;
  await page.locator("[data-task-close]").click();
  await page.locator('[data-task-key="lora_training:task-training-running"]').click();
  await expect(page.locator("[data-task-gpu-message]")).toContainText("Исполнитель подтвердил запуск");
  release();
  await expect(page.locator("[data-task-detail-title]")).toHaveText("Свет предметной съёмки");
  await expect(page.locator("[data-task-gpu-position]")).toBeHidden();
  await expect(page.locator("[data-task-gpu-message]")).toContainText("Исполнитель подтвердил запуск");
});

test("GPU authentication failure clears data despite a late list response", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await page.clock.install();
  await open(page);
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route("**/api/tasks?*", async route => {
    const response = await route.fetch(); await held; await route.fulfill({ response }).catch(() => {});
  });
  await page.route(gpuURL, route => route.fulfill({ status: 401, json: { error: "Сеанс завершён." } }));
  const requested = page.waitForRequest("**/api/tasks?*");
  await page.locator("[data-task-refresh]").dispatchEvent("click"); await requested;
  await page.locator("[data-task-gpu-refresh]").click();
  await expect(page.locator("[data-task-inspector]")).not.toHaveAttribute("open", "");
  release();
  await expect(page.locator("[data-task-list] .task-row")).toHaveCount(0);
  await expect(page.locator("[data-task-detail-body]")).toBeEmpty();
  await expect(page.locator("[data-task-connection]")).toContainText("Сеанс завершён");
});

test("removed source clears GPU and source actions", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await open(page);
  await page.route(detailURL, route => route.fulfill({ status: 404, json: { error: "Задача больше не доступна." } }));
  await page.route(gpuURL, route => route.fulfill({ status: 404, json: { error: "Задача больше не доступна." } }));
  await page.locator("[data-task-gpu-refresh]").click();
  await expect(page.locator("[data-task-detail-title]")).toHaveText("Задача недоступна");
  await expect(page.locator("[data-task-gpu]")).toHaveCount(0);
  await expect(page.locator("[data-task-actions]")).toBeEmpty();
});

test("caption waiting uses its own GPU snapshot", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await page.route("**/api/tasks/detail?kind=lora_caption&id=task-caption-failed", async route => {
    const response = await route.fetch(), detail = await response.json();
    detail.caption.state = "queued"; detail.caption.status = "Ожидаем vision-модель"; detail.caption.error = "";
    delete detail.retry_url; detail.gpu = sample(3, "executor_unavailable");
    await route.fulfill({ json: detail });
  });
  await open(page, "lora_caption:task-caption-failed");
  await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 3");
  await expect(page.locator("[data-task-gpu-message]")).toContainText("Состояние исполнителя GPU пока не подтверждено");
  await expect(page.locator("[data-task-detail-body] img")).toBeVisible();
  await expect(page.locator(".task-detail-progress")).toHaveCount(0);
});

test("terminal tasks and packages do not invent GPU queue positions", async ({ page }, testInfo) => {
  test.skip(!interactiveProjects.has(testInfo.project.name), "lifecycle checks run on phone and desktop");
  await page.clock.install();
  let reads = 0;
  page.on("request", request => { if (new URL(request.url()).pathname === "/api/tasks/gpu") reads++; });
  await open(page, "generation:task-image-completed");
  await expect(page.locator("[data-task-gpu]")).toBeHidden();
  await page.clock.runFor(15000);
  expect(reads).toBe(0);
  await page.locator("[data-task-close]").click();
  await page.locator("[data-task-batch] summary").click();
  await page.getByRole("button", { name: "Детали пакета" }).click();
  await expect(page.locator("[data-task-gpu]")).toBeHidden();
  await page.clock.runFor(15000);
  expect(reads).toBe(0);
});

test("long GPU failure and actions fit at 320px", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "mobile-390", "explicit narrow layout");
  await page.setViewportSize({ width: 320, height: 740 });
  await page.route(gpuURL, route => route.fulfill({ status: 503, json: { error: "fixture" } }));
  await open(page);
  await page.locator("[data-task-gpu-refresh]").click();
  await expect(page.locator("[data-task-gpu-message]")).toContainText("Не удалось обновить");
  await assertNoViewportOverflow(page, "320px GPU failure");
  const retry = await page.locator("[data-task-gpu-refresh]").boundingBox();
  expect(retry.width).toBeGreaterThanOrEqual(44); expect(retry.height).toBeGreaterThanOrEqual(44);
  const actions = await page.locator("[data-task-actions]").boundingBox();
  expect(actions.y + actions.height).toBeLessThanOrEqual(740);
  await page.screenshot({ path: testInfo.outputPath("task-gpu-320-error.png") });
});
