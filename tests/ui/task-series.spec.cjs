const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");
const current = "task-caption-series-preview";
const history = "task-caption-series-history-42";
const row = id => `[data-task-key="lora_caption_series:${id}"]`;
const openSeriesView = async page => {
  await page.goto("/preview/tasks");
  await page.locator('.task-types label:has(input[value="lora_caption"])').click();
  await expect(page.locator('[name="kind"][value="lora_caption"]')).toBeChecked();
  await page.locator('[name="caption_view"]').selectOption("series");
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено серий: 43");
};

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => { window.EventSource = class extends EventTarget { close() {} }; });
  page.on("pageerror", error => { throw error; });
});

test("caption view lists retained series without duplicate jobs or detail fan-out", async ({ page }, info) => {
  let detailReads = 0, posts = 0, gpuReads = 0;
  page.on("request", request => {
    if (request.url().includes("/api/tasks/detail") && new URL(request.url()).searchParams.get("kind") === "lora_caption_series") detailReads++;
    const url = new URL(request.url());
    if (url.pathname === "/api/tasks/gpu" && url.searchParams.get("kind") === "lora_caption_series") gpuReads++;
    if (url.pathname === "/api/tasks/gpu-snapshots" && url.searchParams.getAll("task").some(key => key.startsWith("lora_caption_series:"))) gpuReads++;
    if (request.method() === "POST") posts++;
  });
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await openSeriesView(page);
    await expect(page.locator("[data-task-list] .task-row")).toHaveCount(40);
    await expect(page.locator(row(current))).toContainText("Готово 1 из 3");
    await expect(page.locator(row(current))).toContainText("Ошибки: 1");
    await expect(page.locator('[data-task-key^="lora_caption:"]')).toHaveCount(0);
    expect(detailReads).toBe(0); expect(gpuReads).toBe(0); expect(posts).toBe(0);
    await assertNoViewportOverflow(page, `series ${theme}`);
    const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
    expect(violations).toEqual([]);
    await page.locator(row(current)).scrollIntoViewIfNeeded();
    await page.screenshot({ path: info.outputPath(`series-list-${theme}.png`) });
  }
});

test("history pagination and selected old attempts survive reload", async ({ page }, info) => {
  let posts = 0;
  page.on("request", request => { if (request.method() === "POST") posts++; });
  await page.goto("/preview/tasks?kind=lora_caption_series");
  await expect(page.locator("[data-task-list] .task-row")).toHaveCount(40);
  await page.locator("[data-task-more]").click();
  await expect(page.locator("[data-task-list] .task-row")).toHaveCount(43);
  await page.locator(row(history)).click();
  await expect(page.locator("[data-task-detail-title]")).toContainText("серия 42");
  await expect(page.locator("[data-task-detail-body]")).toContainText("Кадр 3 · Недоступно");
  await expect(page.locator("[data-task-detail-body] .task-detail-retry")).toHaveCount(0);
  await expect(page.locator("[data-task-actions] button, [data-task-actions] a")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("historical-series-detail.png") });
  await page.reload();
  await expect(page.locator("[data-task-detail-title]")).toContainText("серия 42");
  await expect(page.locator('[name="caption_view"]')).toHaveValue("series");
  await page.locator("[data-task-close]").click();
  await expect(page.locator("[data-task-list] .task-row")).toHaveCount(43);
  expect(posts).toBe(0);
});

test("a frame returns to the exact browsed series instead of its latest series link", async ({ page }) => {
  let posts = 0;
  page.on("request", request => { if (request.method() === "POST") posts++; });
  await page.route("**/api/tasks/detail?kind=lora_caption&id=task-caption-completed", async route => {
    const response = await route.fetch(), detail = await response.json();
    detail.series_url = "/tasks?task=lora_caption_series:a-different-latest-series";
    await route.fulfill({ json: detail });
  });
  await page.goto(`/preview/tasks?kind=lora_caption_series&state=partial&search=${encodeURIComponent("Предметы")}&task=lora_caption_series:${current}`);
  await page.getByRole("button", { name: "Кадр 1 · Готово", exact: true }).click();
  await expect(page.locator("[data-task-detail-kind]")).toHaveText("Описание кадра");
  expect(new URL(page.url()).searchParams.get("series")).toBe(`lora_caption_series:${current}`);
  await page.reload();
  await page.getByRole("button", { name: "К серии", exact: true }).click();
  await expect(page.locator("[data-task-detail-kind]")).toHaveText("Серия описаний");
  expect(new URL(page.url()).searchParams.get("task")).toBe(`lora_caption_series:${current}`);
  expect(new URL(page.url()).searchParams.get("state")).toBe("partial");
  expect(new URL(page.url()).searchParams.get("search")).toBe("Предметы");
  expect(new URL(page.url()).searchParams.has("series")).toBe(false);
  expect(posts).toBe(0);
});

test("series search state and dates are independent of frame filters", async ({ page }) => {
  await openSeriesView(page);
  await page.locator('[name="state"]').selectOption("partial");
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено серий: 22");
  await page.locator('[name="search"]').fill("серия 42");
  await expect(page.locator("[data-task-list] .task-row")).toHaveCount(1);
  const response = await page.request.get("/api/tasks?kind=lora_caption_series&search=42");
  const created = (await response.json()).tasks[0].created_at;
  const day = new Intl.DateTimeFormat("sv-SE", { timeZone: "Europe/Moscow" }).format(new Date(created));
  await page.locator('[name="from"]').fill(day); await page.locator('[name="to"]').fill(day);
  await expect(page.locator(row(history))).toBeVisible();
  await page.locator('[name="caption_view"]').selectOption("frames");
  await expect(page.locator('[name="state"]')).toHaveValue("");
  expect(new URL(page.url()).searchParams.get("kind")).toBe("lora_caption");
  await expect(page.locator("[data-task-list]")).toContainText("По этим фильтрам задач нет");
  await page.locator("[data-task-reset]").click();
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 11");
  await expect(page.locator("[data-task-caption-view]")).toBeHidden();
});

test("late history response cannot replace the selected frame view", async ({ page }) => {
  let release, reads = 0;
  const held = new Promise(resolve => { release = resolve; });
  await page.route("**/api/tasks?**", async route => {
    if (new URL(route.request().url()).searchParams.get("kind") !== "lora_caption_series") return route.continue();
    const response = await route.fetch(); reads++; await held; await route.fulfill({ response });
  });
  await page.goto("/preview/tasks");
  await page.locator('.task-types label:has(input[value="lora_caption"])').click();
  await expect(page.locator('[name="kind"][value="lora_caption"]')).toBeChecked();
  await page.locator('[name="caption_view"]').selectOption("series");
  await expect.poll(() => reads).toBe(1);
  await page.locator('[name="caption_view"]').selectOption("frames"); release();
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 2");
  await expect(page.locator('[data-task-key^="lora_caption_series:"]')).toHaveCount(0);
});

test("history recovers after failure and clears on revoked access", async ({ page }) => {
  await openSeriesView(page);
  let mode = "error";
  await page.route("**/api/tasks?**", async route => {
    if (mode === "error") return route.fulfill({ status: 503, json: { error: "История временно недоступна." } });
    if (mode === "denied") return route.fulfill({ status: 403, json: { error: "Доступ к задачам закрыт." } });
    return route.continue();
  });
  await page.locator("[data-task-refresh]").click();
  await expect(page.locator("[data-task-error]")).toBeVisible();
  await expect(page.locator(row(current))).toContainText("Готово 1 из 3");
  mode = "ready"; await page.locator("[data-task-check]").click();
  await expect(page.locator("[data-task-error]")).toBeHidden();
  mode = "denied"; await page.locator("[data-task-refresh]").click();
  await expect(page.locator("[data-task-list] .task-row")).toHaveCount(0);
});

test("series controls summaries and historical detail fit at 320px", async ({ page }, info) => {
  test.skip(info.project.name !== "mobile-390", "one narrow viewport matrix");
  await page.setViewportSize({ width: 320, height: 740 });
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.goto(`/preview/tasks?kind=lora_caption_series&search=${encodeURIComponent("серия 42")}`);
    await expect(page.locator(row(history))).toBeVisible();
    await assertNoViewportOverflow(page, `series 320px ${theme}`);
    await page.locator(row(history)).scrollIntoViewIfNeeded();
    await page.screenshot({ path: info.outputPath(`history-320-${theme}.png`) });
    await page.locator(row(history)).click();
    await assertNoViewportOverflow(page, `historical detail 320px ${theme}`);
    await page.screenshot({ path: info.outputPath(`history-detail-320-${theme}.png`) });
  }
});
