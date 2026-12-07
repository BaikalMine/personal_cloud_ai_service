const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");
const row = (page, name) => page.locator(`[data-update-component="${name}"]`);
async function open(page, scenario = "") {
  await installPreviewClock(page);
  await page.goto("/preview/updates" + (scenario ? "?scenario=" + scenario : ""));
  await settlePage(page);
  await expect(page.locator("[data-updates-page]")).toHaveAttribute("data-updates-ready", "true");
}
for (const theme of ["light", "dark"]) test(`updates ${theme} layout and accessibility`, async ({ page }, info) => {
  await page.emulateMedia({ colorScheme: theme }); await open(page);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Обновления");
  await expect(page.getByRole("heading", { name: "Работающая сборка Gateway" })).toBeVisible();
  await expect(row(page, "gateway")).toContainText("Исходники на хосте");
  await expect(row(page, "comfyui")).toContainText("Требует внимания");
  await expect(row(page, "openwebui").getByRole("button", { name: "Установить", exact: true })).toBeEnabled();
  await expect(page.getByRole("button", { name: "Проверить", exact: true })).toBeDisabled();
  await expect(page.getByRole("button", { name: "Установить выбранное" })).toBeDisabled();
  await assertNoViewportOverflow(page, theme);
  const a11y = await new AxeBuilder({ page }).include("main").analyze();
  expect(a11y.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
  await page.screenshot({ path: info.outputPath(`updates-${theme}.png`), fullPage: true });
  if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") {
    await expect(page).toHaveScreenshot(`updates-${theme}.png`, { fullPage: true });
  }
});
test("updates selection, exact batch confirmation and cancellation", async ({ page }) => {
  await open(page); const writes = [];
  page.on("request", r => { if (r.method() === "POST" && r.url().includes("/admin/updates")) writes.push(r); });
  await page.getByLabel("Выбрать Gateway", { exact: true }).check();
  await expect(page.getByRole("button", { name: "Проверить", exact: true })).toBeEnabled();
  await expect(page.getByRole("button", { name: "Установить выбранное" })).toBeDisabled();
  await page.getByLabel("Выбрать OpenWebUI", { exact: true }).check();
  await expect(page.locator("[data-updates-selection]")).toHaveText("Выбрано: 2");
  await page.getByRole("button", { name: "Установить выбранное" }).click();
  await expect(page.getByRole("dialog")).toContainText("Gateway, OpenWebUI");
  await expect(page.getByRole("dialog")).not.toContainText("ComfyUI");
  await page.getByRole("button", { name: "Отмена", exact: true }).click();
  expect(writes).toHaveLength(0);
  await expect(page.getByLabel("Выбрать Gateway", { exact: true })).toBeChecked();
  await page.getByRole("button", { name: "Установить выбранное" }).click();
  await page.getByRole("button", { name: "Подтвердить", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Обработка команды завершена" })).toBeVisible();
  expect(writes).toHaveLength(1);
  const form = new URLSearchParams(writes[0].postData());
  expect(form.getAll("components")).toEqual(["gateway", "openwebui"]);
  expect(form.get("confirm_install")).toBe("1");
});
test("updates direct install stays isolated from batch selection", async ({ page }) => {
  await open(page);
  await page.getByLabel("Выбрать Gateway", { exact: true }).check();
  await page.getByLabel("Выбрать ComfyUI", { exact: true }).check();
  await row(page, "openwebui").getByRole("button", { name: "Установить", exact: true }).click();
  await expect(page.getByRole("dialog")).toContainText("OpenWebUI");
  await expect(page.getByRole("dialog")).not.toContainText("Gateway");
  await page.getByRole("button", { name: "Подтвердить", exact: true }).click();
  await expect(page.locator(".updates-result")).toContainText("Компоненты: OpenWebUI");
  await expect(page.locator(".updates-result")).not.toContainText("Gateway");
  await expect(page.getByLabel("Выбрать OpenWebUI", { exact: true })).toBeChecked();
});
test("updates check and select all preserve native form action", async ({ page }) => {
  await open(page);
  await page.getByLabel("Выбрать все", { exact: true }).check();
  await expect(page.locator("[data-updates-selection]")).toHaveText("Выбрано: 3");
  await page.getByLabel("Выбрать ComfyUI", { exact: true }).uncheck();
  expect(await page.getByLabel("Выбрать все", { exact: true }).evaluate(node => node.indeterminate)).toBe(true);
  await page.getByRole("button", { name: "Проверить", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Проверка завершена" })).toBeVisible();
  await expect(page.getByRole("dialog")).toBeHidden();
  await expect(page.getByLabel("Выбрать Gateway", { exact: true })).toBeChecked();
  await expect(page.getByLabel("Выбрать ComfyUI", { exact: true })).not.toBeChecked();
});
test("updates unknown and failed sources never claim current versions", async ({ page }) => {
  test.setTimeout(60000);
  for (const scenario of ["offline", "stale", "unknown", "empty", "unconfirmed"]) {
    await open(page, scenario);
    await expect(page.getByRole("button", { name: "Установить выбранное" })).toBeDisabled();
    await expect(page.locator('.updates-component [data-tone="success"]')).toHaveCount(0);
    if (scenario === "empty") await expect(page.getByRole("heading", { name: "Нет сведений о компонентах" })).toBeVisible();
    if (scenario === "unconfirmed") await expect(page.locator(".updates-result")).toContainText("Не повторяйте установку");
    await assertNoViewportOverflow(page, scenario);
  }
});
test("updates long versions and diagnostics fit mobile and desktop", async ({ page }, info) => {
  await open(page, "long"); await row(page, "comfyui").locator("summary").click();
  for (const width of [320, 640, 1280]) { await page.setViewportSize({ width, height: 900 }); await assertNoViewportOverflow(page, "updates " + width); }
  await page.evaluate(() => { document.activeElement?.blur(); window.scrollTo(0, 0); });
  await page.screenshot({ path: info.outputPath("updates-details.png"), fullPage: true });
});
test("updates pending submission does not send a second command", async ({ page }) => {
  await open(page); let release, writes = 0;
  await page.getByLabel("Выбрать OpenWebUI", { exact: true }).check();
  await page.route("**/admin/updates", async route => {
    if (route.request().method() !== "POST") return route.continue();
    writes++; const response = await route.fetch();
    await new Promise(resolve => { release = resolve; });
    await route.fulfill({ response });
  });
  const submitted = await page.evaluate(() => {
    const form = document.querySelector("[data-updates-form]");
    const check = form.querySelector('button[value="check"]');
    form.requestSubmit(check);
    const result = { busy: form.getAttribute("aria-busy"), progress: form.querySelector("[data-updates-progress]").textContent };
    form.requestSubmit(check);
    return result;
  });
  await expect.poll(() => Boolean(release)).toBe(true);
  expect(submitted).toEqual({ busy: "true", progress: "Проверяем выбранные компоненты..." });
  expect(writes).toBe(1); release();
  await expect(page.getByRole("heading", { name: "Проверка завершена" })).toBeVisible();
  expect(writes).toBe(1);
});
test("updates native confirmation is usable without JavaScript", async ({ browser }) => {
  const context = await browser.newContext({ javaScriptEnabled: false }); const page = await context.newPage();
  try {
    await page.goto((process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080") + "/preview/updates");
    await expect(page.locator("[data-updates-native-confirm]")).toBeVisible();
    await page.locator('input[name="confirm_install"]').check();
    await row(page, "openwebui").getByRole("button", { name: "Установить", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Обработка команды завершена" })).toBeVisible();
    await page.getByRole("link", { name: "Версии и совместимость", exact: true }).first().click();
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Версии и совместимость");
  } finally { await context.close(); }
});
