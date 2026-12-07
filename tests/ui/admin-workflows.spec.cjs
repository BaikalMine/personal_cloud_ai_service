const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

async function open(page, suffix = "") {
  await installPreviewClock(page);
  await page.goto("/preview/workflows" + suffix);
  await settlePage(page);
}

for (const theme of ["light", "dark"]) {
  test("workflow " + theme + " hierarchy, components and keyboard", async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: theme });
    await open(page);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Модели и workflow");
    await expect(page.locator("[data-workflow-id]")).toHaveCount(6);
    await expect(page.locator(".compatibility-result-count")).toContainText("6 из 6");
    await expect(page.locator('[data-workflow-id="video-post"]')).toContainText("v5");
    await expect(page.locator('[data-workflow-id="flux-text"]')).toContainText("Версия manifest не указана");
    await expect(page.locator('[data-workflow-id="video-frames"] .compatibility-state')).toHaveText("Совместим");
    await assertNoViewportOverflow(page, "workflow " + theme);
    const a11y = await new AxeBuilder({ page }).include("main").analyze();
    expect(a11y.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
    await page.screenshot({ path: info.outputPath("workflows-" + theme + ".png"), fullPage: true });
    if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") {
      await expect(page).toHaveScreenshot("workflows-" + theme + ".png", { fullPage: true, stylePath: require("node:path").join(__dirname, "visual-stability.css") });
    }
    const row = page.locator('[data-workflow-id="flux-edit"]');
    const disclosure = row.locator(".compatibility-detail > summary");
    await disclosure.focus(); await page.keyboard.press("Enter");
    await expect(row.getByRole("heading", { name: "Обязательные для этого графа" })).toBeVisible();
    await expect(row.getByRole("heading", { name: "Опциональные ветки" })).toBeVisible();
    await expect(row.locator(".compatibility-files")).toContainText("qwen3_8b_preview.gguf");
    await expect(row.locator(".compatibility-files")).toContainText("flux2_vae.safetensors");
    await expect(row.locator(".compatibility-branches")).toContainText("Не выбрана");
    await expect(row.locator(".compatibility-missing")).toHaveText("Нет в каталоге");
    await expect(row.locator(".compatibility-state")).toHaveText("Совместим");
    await expect(disclosure).toBeFocused();
    await assertNoViewportOverflow(page, "workflow open dependencies");
    await row.screenshot({ path: info.outputPath("workflow-components-" + theme + ".png") });
    await page.keyboard.press("Enter");
    await expect(row.locator(".compatibility-detail")).not.toHaveAttribute("open", "");
  });
}

test("workflow filters, clear, reload and explicit refresh retain context", async ({ page }) => {
  const writes = [];
  page.on("request", r => { if (r.method() !== "GET") writes.push({ url: r.url(), body: r.postData() }); });
  await open(page);
  await page.getByLabel("Поиск", { exact: true }).fill("SeedVR2");
  await page.getByLabel("Семейство", { exact: true }).selectOption("Flux2");
  await page.getByLabel("Состояние", { exact: true }).selectOption("ok");
  await page.getByRole("button", { name: "Найти", exact: true }).click();
  await expect(page.locator("[data-workflow-id]")).toHaveCount(1);
  await expect(page.locator(".compatibility-result-count")).toContainText("1 из 6");
  await page.reload();
  await expect(page.getByLabel("Поиск", { exact: true })).toHaveValue("SeedVR2");
  await page.getByRole("button", { name: "Обновить каталог и проверить" }).click();
  await expect(page.getByRole("status")).toContainText("Проверка завершена");
  await expect(page.locator("[data-workflow-id]")).toHaveCount(1);
  await expect(page.getByLabel("Состояние", { exact: true })).toHaveValue("ok");
  expect(writes).toHaveLength(1);
  expect(writes[0].url).toContain("/admin/workflows?"); expect(writes[0].body).toBe("csrf=preview");
  await page.getByRole("link", { name: "Сбросить фильтры" }).click();
  await expect(page.locator("[data-workflow-id]")).toHaveCount(6);
  await page.getByLabel("Поиск", { exact: true }).fill("absent-model");
  await page.getByRole("button", { name: "Найти", exact: true }).click();
  await expect(page.getByText("Нет сценариев по выбранным фильтрам.")).toBeVisible();
  await expect(page.locator(".compatibility-result-count")).toContainText("0 из 6");
});

test("workflow stale, offline and empty are distinct", async ({ page }, info) => {
  await open(page, "?scenario=stale");
  await expect(page.getByRole("status")).toContainText("совместимость после обновления не подтверждена");
  await expect(page.locator("[data-workflow-id]")).toHaveCount(6);
  await page.getByText("Причина", { exact: true }).click();
  await expect(page.getByText("каталог нод ComfyUI вернул HTTP 503", { exact: true })).toBeVisible();
  await assertNoViewportOverflow(page, "workflow stale");
  await page.screenshot({ path: info.outputPath("workflow-stale.png"), fullPage: true });
  await page.goto("/preview/workflows?scenario=offline");
  await expect(page.getByRole("heading", { name: "Проверка недоступна" })).toBeVisible();
  await expect(page.locator(".compatibility-table")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Обновить каталог и проверить" })).toBeVisible();
  await page.screenshot({ path: info.outputPath("workflow-offline.png"), fullPage: true });
  await page.goto("/preview/workflows?scenario=empty");
  await expect(page.getByText("Сценарии пока не найдены.")).toBeVisible();
  await expect(page.locator(".compatibility-result-count")).toContainText("0 из 0");
});

test("workflow long values and dependencies fit narrow and enlarged layouts", async ({ page }, info) => {
  test.skip(info.project.name !== "desktop-1440", "additional widths are checked once per browser");
  await open(page, "?scenario=long");
  for (const width of [320, 640, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    const detail = page.locator('[data-workflow-id="video-post"] .compatibility-detail');
    if (await detail.getAttribute("open") === null) await detail.locator("summary").click();
    await assertNoViewportOverflow(page, "workflow " + width);
    const overflowing = await page.locator(".compatibility-row td, .compatibility-row code, .compatibility-page button").evaluateAll(nodes => nodes.filter(node => node.clientWidth > 0 && node.scrollWidth > node.clientWidth + 2).map(node => node.outerHTML));
    expect(overflowing).toEqual([]);
    await page.screenshot({ path: info.outputPath("workflow-long-" + width + ".png"), fullPage: true });
  }
});

test("workflow remains usable without JavaScript", async ({ browser }, info) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: info.project.use.viewport, baseURL: process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080" });
  const page = await context.newPage();
  try {
    await page.goto("/preview/workflows");
    await page.getByLabel("Семейство", { exact: true }).selectOption("Krea2");
    await page.getByRole("button", { name: "Найти", exact: true }).click();
    await expect(page.locator("[data-workflow-id]")).toHaveCount(1);
    await page.locator(".compatibility-detail summary").click();
    await expect(page.getByRole("heading", { name: "Обязательные для этого графа" })).toBeVisible();
    await page.getByRole("button", { name: "Обновить каталог и проверить" }).click();
    await expect(page.getByRole("status")).toContainText("Проверка завершена");
  } finally { await context.close(); }
});
