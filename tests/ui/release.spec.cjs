const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

for (const colorScheme of ["light", "dark"]) test.describe(colorScheme, () => {
  test.use({ colorScheme });
  test("build identity, compatibility, recovery and keyboard report", async ({ page }, info) => {
    const writes = [];
    page.on("request", request => { if (!["GET", "HEAD"].includes(request.method())) writes.push(request.url()); });
    await page.goto("/preview/release");
    await settlePage(page);
    await expect(page.getByRole("heading", { name: "Версии и совместимость", exact: true })).toBeVisible();
    await expect(page.locator(".release-peer")).toHaveCount(5);
    await expect(page.locator(".release-status")).toHaveText(["API совместим", "API несовместим", "Версия не подтверждена", "API совместим", "Нет ответа"]);
    await expect(page.getByText("Сборка не привязана к выпуску.", { exact: false })).toBeVisible();
    const disclosure = page.locator(".release-peer summary").first();
    await disclosure.focus(); await page.keyboard.press("Enter");
    await expect(disclosure.locator("..")).toHaveAttribute("open", "");
    await expect(page.locator(".release-contract").first()).toBeVisible();
    await assertNoViewportOverflow(page, "release expanded");
    const audit = await new AxeBuilder({ page }).analyze();
    expect(audit.violations.filter(item => ["serious", "critical"].includes(item.impact))).toEqual([]);
    await page.screenshot({ path: info.outputPath("release-expanded.png"), fullPage: true });
    const download = page.waitForEvent("download");
    await page.getByRole("link", { name: "Отчёт JSON" }).click();
    expect((await download).suggestedFilename()).toBe("gateway-builds.json");
    await page.getByRole("link", { name: "Обновить данные", exact: true }).focus();
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/admin\/release$/);
    await expect(page.locator(".release-peer")).toHaveCount(5);
    expect(writes).toEqual([]);
    await page.setViewportSize({width:320,height:780});
    await assertNoViewportOverflow(page,"release 320px");
    await expect(page.getByRole("link", { name:"Отчёт JSON" })).toBeVisible();
    await page.screenshot({path:info.outputPath("release-320.png"),fullPage:true});
  });
  test("updates distinguishes running binary from checkout", async ({ page }) => {
    await page.goto("/preview/updates"); await settlePage(page);
    await expect(page.getByText("Исходники на хосте", {exact:true})).toBeVisible();
    await page.getByRole("link", {name:"Версии и совместимость"}).click();
    await expect(page.getByRole("heading", {name:"Версии и совместимость",exact:true})).toBeVisible();
  });
});
