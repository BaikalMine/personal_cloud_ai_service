const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

async function open(page, query = "") {
  await installPreviewClock(page);
  await page.goto("/preview/metrics" + (query ? "?" + query : ""));
  await settlePage(page);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Метрики");
}

for (const theme of ["light", "dark"]) test(`metrics ${theme} layout and accessibility`, async ({ page }, info) => {
  await page.emulateMedia({ colorScheme: theme }); await open(page);
  await expect(page.getByLabel("Период", { exact: true })).toHaveValue("24h");
  await expect(page.locator(".metrics-chart-bucket")).toHaveCount(48);
  const bars = await page.locator(".metrics-chart-active").evaluateAll(nodes => nodes.map(n => n.getBoundingClientRect().height));
  expect(bars.some(height => height > 50)).toBe(true);
  await expect(page.getByRole("heading", { name: "На момент открытия" })).toBeVisible();
  await expect(page.locator(".metrics-snapshot-state")).toHaveText(["Свежий снимок", "Свежий снимок"]);
  if (page.viewportSize().width <= 700) {
    const result = page.locator(".metrics-result-value").first();
    const valueBox = await result.boundingBox();
    const cellBox = await result.locator("..").boundingBox();
    const timeBox = await result.locator("..").locator(".metrics-secondary").boundingBox();
    expect(valueBox.x).toBeGreaterThan(cellBox.x + cellBox.width * 0.35);
    expect(timeBox.y).toBeGreaterThanOrEqual(valueBox.y + valueBox.height);
  }
  await assertNoViewportOverflow(page, theme);
  const a11y = await new AxeBuilder({ page }).include("main").analyze();
  expect(a11y.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
  await page.screenshot({ path: info.outputPath(`metrics-${theme}.png`), fullPage: true });
  if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") await expect(page).toHaveScreenshot(`metrics-${theme}.png`, { fullPage: true });
  await page.locator('[aria-labelledby="metrics-latency-title"]').screenshot({ path: info.outputPath(`metrics-latency-${theme}.png`) });
});

test("metrics periods use native GET and retain the selected window on refresh", async ({ page }) => {
  await open(page); const writes = [];
  page.on("request", r => { if (r.method() !== "GET") writes.push(r.url()); });
  for (const [period, count] of [["1h", 12], ["7d", 56], ["24h", 48]]) {
    await page.getByLabel("Период", { exact: true }).selectOption(period);
    await page.getByRole("button", { name: "Применить", exact: true }).click();
    await expect(page).toHaveURL(new RegExp("/admin/metrics\\?period=" + period));
    await expect(page.locator(".metrics-chart-bucket")).toHaveCount(count);
    await page.getByRole("link", { name: "Обновить метрики", exact: true }).click();
    await expect(page.getByLabel("Период", { exact: true })).toHaveValue(period);
  }
  expect(writes).toEqual([]);
});

test("metrics missing history differs from observed zero", async ({ page }) => {
  await open(page);
  await expect(page.locator(".metrics-chart-bucket.is-missing")).toHaveCount(2);
  await page.getByText("Значения графика", { exact: true }).click();
  await expect(page.getByRole("table").first()).toContainText("Нет данных");
  await open(page, "scenario=zero");
  await expect(page.locator(".metrics-chart-bucket.is-missing")).toHaveCount(0);
  await expect(page.locator(".metrics-chart-active")).toHaveCount(48);
  await expect(page.getByRole("heading", { name: "Нет снимков нагрузки за период" })).toHaveCount(0);
  await open(page, "scenario=empty");
  await expect(page.getByRole("heading", { name: "Нет снимков нагрузки за период" })).toBeVisible();
  await expect(page.locator(".metrics-chart")).toHaveCount(0);
  await expect(page.locator(".metrics-results")).toContainText("Нет завершений");
  await expect(page.locator(".metrics-timing")).toContainText("Нет измерений");
  await expect(page.locator(".metrics-snapshot-state")).toHaveText(["Нет снимка", "Нет снимка"]);
  await expect(page.locator("#metrics-outcomes-title")).toBeVisible();
  await expect(page.locator("#metrics-latency-title")).toBeVisible();
  await assertNoViewportOverflow(page, "empty");
});

test("metrics stale snapshots and cancellation-only outcomes stay explicit", async ({ page }) => {
  await open(page, "scenario=stale");
  await expect(page.locator(".metrics-snapshot-state")).toHaveText(["Устаревший снимок", "Устаревший снимок"]);
  await expect(page.locator(".metrics-snapshots").first()).toContainText("Нет данных");
  await open(page, "scenario=cancelled");
  await expect(page.locator(".metrics-results")).toContainText("Нет завершений");
  await expect(page.locator(".metrics-results")).not.toContainText("0%");
  await expect(page.locator("#metrics-outcomes-title").locator("..").locator("..")).toContainText("Нет завершений");
  await open(page, "scenario=limited");
  await expect(page.getByText("30 наиболее частых групп", { exact: true })).toBeVisible();
  await expect(page.getByText("Последние 20", { exact: true })).toBeVisible();
});

test("metrics long values and diagnostics fit at narrow width and zoom", async ({ page }, info) => {
  await open(page, "scenario=long");
  await page.getByText("Подробности ошибки", { exact: true }).first().click();
  await page.getByText("Диагностика", { exact: true }).first().click();
  await expect(page.locator(".metrics-failures")).toContainText("<script>never()</script>");
  for (const width of [320, 640, 1280]) { await page.setViewportSize({ width, height: 900 }); await assertNoViewportOverflow(page, "metrics " + width); }
  await page.evaluate(() => { document.documentElement.style.zoom = "2"; });
  const zoomBounds = await page.evaluate(() => ({
    viewport: innerWidth, width: document.documentElement.scrollWidth,
    outside: Array.from(document.querySelectorAll("body *")).map(node => ({
      tag: node.tagName, cls: node.className?.baseVal || node.className,
      right: node.getBoundingClientRect().right, width: node.getBoundingClientRect().width,
      client: node.clientWidth, scroll: node.scrollWidth
    })).filter(node => node.width > 0 && node.right > innerWidth + 1).slice(0, 30)
  }));
  if (zoomBounds.width > zoomBounds.viewport + 1) console.log("metrics zoom bounds", JSON.stringify(zoomBounds));
  await assertNoViewportOverflow(page, "200 percent");
  await page.evaluate(() => { document.documentElement.style.zoom = ""; document.activeElement?.blur(); window.scrollTo(0, 0); });
  await page.screenshot({ path: info.outputPath("metrics-details.png"), fullPage: true });
});

test("metrics error offers retry without displaying a zero report", async ({ page }) => {
  await open(page, "scenario=error&period=7d");
  await expect(page.getByRole("alert")).toContainText("Метрики не загружены");
  await expect(page.locator(".metrics-results")).toHaveCount(0);
  await page.getByRole("link", { name: "Повторить", exact: true }).click();
  await expect(page.getByLabel("Период", { exact: true })).toHaveValue("7d");
  await expect(page.locator(".metrics-chart-bucket")).toHaveCount(56);
  await open(page, "period=invalid");
  await expect(page.getByRole("alert")).toContainText("Выберите период");
});

test("metrics secondary reports keep their own periods and safe links", async ({ page }) => {
  await open(page, "period=1h");
  await page.getByText("HTTP и сервисная активность", { exact: true }).click();
  await expect(page.getByRole("heading", { name: "Сервисы · последние 30 дней" })).toBeVisible();
  await expect(page.getByText("Запросов за 7 дней", { exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Открыть задание", exact: true }).first()).toHaveAttribute("href", "/admin/jobs/job-preview-minimax-000001");
  await page.getByText("Последние проверки зависимостей и фоновых задач", { exact: true }).click();
  await assertNoViewportOverflow(page, "secondary reports");
});

test("metrics period and history values work without JavaScript", async ({ browser }) => {
  const context = await browser.newContext({ javaScriptEnabled: false }); const page = await context.newPage();
  try {
    await page.goto((process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080") + "/preview/metrics");
    await page.getByLabel("Период", { exact: true }).selectOption("1h");
    await page.getByRole("button", { name: "Применить", exact: true }).click();
    await expect(page.locator(".metrics-chart-bucket")).toHaveCount(12);
    await page.getByText("Значения графика", { exact: true }).click();
    await expect(page.getByRole("table").first()).toBeVisible();
    await expect(page.getByRole("table").first()).toContainText("Нет данных");
  } finally { await context.close(); }
});

test("metrics keyboard reaches scrolling data and disclosures", async ({ page }) => {
  await page.setViewportSize({ width: 768, height: 1024 }); await open(page);
  const region = page.getByRole("region", { name: "Результаты workflow и моделей", exact: true });
  await region.focus(); await expect(region).toBeFocused();
  await page.keyboard.press("ArrowRight");
  await expect.poll(() => region.evaluate(node => node.scrollLeft)).toBeGreaterThan(0);
  const disclosure = page.getByText("Значения графика", { exact: true });
  await disclosure.focus(); await page.keyboard.press("Enter");
  await expect(page.getByRole("region", { name: "Снимки нагрузки", exact: true })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("region", { name: "Снимки нагрузки", exact: true })).toBeHidden();
});
