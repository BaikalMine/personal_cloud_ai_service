const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");
const route = admin => "/preview/" + (admin ? "admin-suggestions" : "suggestions");
async function open(page, admin, query = "") {
  await installPreviewClock(page);
  await page.goto(route(admin) + query);
  await settlePage(page);
  await expect(page.locator("main h1")).toHaveText("Предложения");
  await expect(page.locator("main")).toHaveAttribute("data-suggestions-page", "");
}
for (const admin of [false, true]) {
  for (const theme of ["light", "dark"]) test((admin ? "admin " : "user ") + theme + " layout and accessibility", async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: theme }); await open(page, admin);
    await expect(page.locator(".sg-item")).toHaveCount(3);
    await expect(page.locator("main svg")).not.toHaveCount(0);
    const axe = await new AxeBuilder({ page }).include("main").analyze();
    expect(axe.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
    await assertNoViewportOverflow(page, theme);
    await page.screenshot({ path: info.outputPath((admin ? "admin-" : "user-") + theme + ".png"), fullPage: true });
    if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") await expect(page).toHaveScreenshot((admin ? "admin-" : "user-") + theme + ".png", { fullPage: true });
  });
  test((admin ? "admin" : "user") + " long text keyboard and zoom", async ({ page }) => {
    await open(page, admin, "?scenario=long");
    const details = page.locator(admin ? ".sg-case" : ".sg-detail").first();
    if (!(await details.getAttribute("open") !== null)) {
      await details.locator("summary").first().focus(); await page.keyboard.press("Enter");
    }
    await expect(details).toContainText("<script>never()</script>");
    expect(await page.evaluate(() => typeof window.never)).toBe("undefined");
    for (const width of [320, 640, 1280]) { await page.setViewportSize({ width, height: 900 }); await assertNoViewportOverflow(page, "long " + width); }
    await page.evaluate(() => document.documentElement.style.zoom = "2");
    await assertNoViewportOverflow(page, "zoom");
  });
  test((admin ? "admin" : "user") + " empty and error states", async ({ page }) => {
    await open(page, admin, "?scenario=empty");
    await expect(page.locator(".sg-item")).toHaveCount(0);
    await expect(page.locator(".sg-empty")).toContainText("Предложений пока нет");
    await open(page, admin, "?scenario=error");
    await expect(page.getByRole("alert").filter({ hasText: admin ? "Предложения не загружены" : "Не удалось отправить" })).toBeVisible();
    if (admin) {
      await expect(page.locator(".sg-item")).toHaveCount(0);
      await page.getByRole("link", { name: "Повторить", exact: true }).click();
      await expect(page.locator(".sg-item")).toHaveCount(3);
    }
  });
}
test("user attachment choice draft and validation", async ({ page }) => {
  await open(page, false);
  await expect(page.locator('.sg-kind input[name="kind"]')).toHaveCount(4);
  await page.getByLabel("Название", { exact: true }).fill("Новый workflow");
  await page.getByRole("button", { name: "Отправить", exact: true }).click();
  await expect(page.locator(".sg-form-error").first()).toContainText("от 10 до 4000");
  await expect(page.getByLabel("Описание", { exact: true })).toBeFocused();
  await page.locator(".sg-attachments > summary").click();
  await page.locator('input[type="file"]').setInputFiles({ name: "workflow.json", mimeType: "application/json", buffer: Buffer.from('{"version":1}') });
  await expect(page.locator("[data-suggestion-file-name]")).toHaveText("workflow.json");
  await page.getByRole("button", { name: "Сохранить черновик" }).click();
  await expect(page).toHaveURL(/edit=12/);
  await expect(page.locator(".sg-saved-file")).toContainText("portrait-workflow.json");
});
test("one native user POST and busy state", async ({ page }) => {
  await open(page, false);
  await page.getByLabel("Название", { exact: true }).fill("Текстовая идея");
  await page.getByLabel("Описание", { exact: true }).fill("Подробное описание новой идеи");
  const writes = []; let release;
  const hold = new Promise(resolve => release = resolve);
  await page.route("**/suggestions", async route => {
    if (route.request().method() !== "POST") return route.continue();
    writes.push(route.request().postData()); await hold; await route.continue();
  });
  const busy = await page.evaluate(() => {
    const form = document.querySelector(".sg-form"), button = form.querySelector('[value="submit"]');
    form.requestSubmit(button); form.requestSubmit(button);
    return document.querySelector("main").getAttribute("aria-busy");
  });
  expect(busy).toBe("true");
  await expect.poll(() => writes.length).toBe(1);
  expect(writes[0]).toContain('name="action"'); expect(writes[0]).toContain("submit");
  release();
  await expect(page).toHaveURL(/message=changed/);
});
test("admin rejection validation preserves comment and sends decision", async ({ page }) => {
  await open(page, true);
  const form = page.locator('[action$="/9/decision"]');
  await form.locator("textarea").fill("Не");
  await form.getByRole("button", { name: "Отклонить", exact: true }).click();
  await expect(form.locator("[data-suggestion-form-error]")).toContainText("от 3 до 1000");
  await expect(form.locator("textarea")).toHaveValue("Не");
  await form.locator("textarea").fill("Не подходит выбранная модель.");
  const request = page.waitForRequest(r => r.method() === "POST" && r.url().includes("/9/decision"));
  await form.getByRole("button", { name: "Отклонить", exact: true }).click();
  const values = new URLSearchParams((await request).postData());
  expect(values.get("decision")).toBe("rejected"); expect(values.get("comment")).toBe("Не подходит выбранная модель.");
  await expect(page).toHaveURL(/message=changed/);
});
test("admin scan safety unavailable retry and unknown write outcome", async ({ page }) => {
  await open(page, true, "?scenario=unsafe");
  await expect(page.getByRole("button", { name: "Принять в работу" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Скачать проверенный JSON" })).toHaveCount(0);
  await expect(page.locator('a[href="https://example.com/flagged"]')).toHaveCount(0);
  await open(page, true, "?scenario=unavailable");
  await expect(page.getByRole("button", { name: "Проверить повторно" })).toBeDisabled();
  await expect(page.getByText("Приём скрыт", { exact: true })).toBeVisible();
  await open(page, true, "?scenario=uncertain");
  for (const button of await page.locator('main button[type="submit"]').all()) await expect(button).toBeDisabled();
  await page.getByRole("link", { name: "Обновить предложения" }).click();
  await expect(page.getByRole("button", { name: "Принять в работу" })).toBeEnabled();
});
test("checked JSON download and diagnostic disclosure", async ({ page }) => {
  await open(page, true);
  const download = page.waitForEvent("download");
  await page.getByRole("link", { name: "Скачать проверенный JSON" }).click();
  expect((await download).suggestedFilename()).toBe("portrait-motion.json");
  const summary = page.locator("[data-suggestion-diagnostics] > summary").first();
  await summary.focus(); await page.keyboard.press("Enter");
  await expect(page.locator("[data-suggestion-diagnostics]").first()).toHaveAttribute("open", "");
});
test("draft deletion cancel and confirmed native POST", async ({ page }) => {
  await open(page, false);
  await page.getByRole("button", { name: "Удалить черновик #12", exact: true }).click();
  await expect(page.locator(".confirm-dialog")).toContainText("нельзя отменить");
  await page.getByRole("button", { name: "Отмена", exact: true }).click();
  const request = page.waitForRequest(r => r.method() === "POST" && r.url().includes("/12/delete"));
  await page.getByRole("button", { name: "Удалить черновик #12", exact: true }).click();
  await page.locator(".confirm-dialog").getByRole("button", { name: "Подтвердить", exact: true }).click();
  expect(new URLSearchParams((await request).postData()).get("confirm_delete")).toBe("1");
  await expect(page).toHaveURL(/message=changed/);
});
for (const admin of [false, true]) test((admin ? "admin" : "user") + " native no-JavaScript flow", async ({ browser }, info) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: info.project.use.viewport, locale: "ru-RU", reducedMotion: "reduce" });
  const page = await context.newPage();
  await page.goto((process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080") + route(admin));
  if (admin) {
    const form = page.locator('[action$="/9/decision"]'); await form.locator("textarea").fill("Подходит для проверки качества.");
    await form.getByRole("button", { name: "Принять в работу" }).click();
  } else {
    await page.getByLabel("Подтверждаю удаление").check();
    await page.getByRole("button", { name: "Удалить черновик #12" }).click();
  }
  await expect(page).toHaveURL(/message=changed/);
  await assertNoViewportOverflow(page, "no-js");
  await context.close();
});
