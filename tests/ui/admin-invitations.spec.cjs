const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { settlePage, assertNoViewportOverflow, expectFocusInside } = require("./helpers.cjs");
const form = page => page.locator("[data-admin-invite-form]");
const input = (page, name) => form(page).locator(`[name="${name}"]`);
async function open(page) { await page.goto("/admin/invites"); await settlePage(page); await expect(page.locator("[data-access-templates]")).toBeVisible(); }
async function preset(page, key) { await page.locator("[data-template-choice]").selectOption(key); await page.locator("[data-template-apply]").click(); }
async function bounded(page, name, value) { await input(page, name + "_unlimited").uncheck(); await input(page, name + "_limit").fill(String(value)); }
test.beforeEach(async ({ page }) => page.on("pageerror", error => { throw error; }));

test("separate quotas, account lifetime and server review in both themes", async ({ page }, info) => {
  await open(page); await preset(page, "photo-video");
  await bounded(page, "image_generation_daily", 12); await bounded(page, "image_generation_total", 50);
  await bounded(page, "video_generation_daily", 2); await bounded(page, "video_generation_total", 8);
  await input(page, "invite_ttl_hours").fill("1"); await input(page, "account_type").selectOption("temporary"); await input(page, "temporary_account_hours").fill("168");
  await expect(form(page).locator('[data-access-fact="photo"]')).toHaveText("12 в сутки; 50 всего");
  await expect(form(page).locator('[data-access-fact="video"]')).toHaveText("2 в сутки; 8 всего");
  await page.locator("[data-invite-submit]").click(); await settlePage(page);
  await expect(page.locator("[data-invite-submit]")).toContainText("Создать приглашение");
  await expect(input(page, "invite_ttl_hours")).toHaveValue("1"); await expect(input(page, "temporary_account_hours")).toHaveValue("168");
  await expect(input(page, "invite_review")).toHaveValue(/^[a-f0-9]{64}$/);
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme }); await page.evaluate(() => scrollTo(0, 0));
    await assertNoViewportOverflow(page, "invitation " + theme); await page.screenshot({ path: info.outputPath("invitation-" + theme + ".png"), fullPage: true });
  }
  const axe = await new AxeBuilder({ page }).include(".access-workspace").withTags(["wcag2a", "wcag2aa", "wcag21aa"]).analyze(); expect(axe.violations).toEqual([]);
  await input(page, "video_generation_daily_limit").fill("3");
  await expect(input(page, "invite_review")).toHaveValue(""); await expect(page.locator("[data-invite-submit]")).toContainText("Проверить приглашение");
});

test("training-only priority remains available and is submitted independently", async ({ page }) => {
  await open(page); await preset(page, "training"); await input(page, "grant_quick_generation").uncheck();
  await expect(input(page, "queue_priority")).toBeEnabled(); await input(page, "queue_priority").check();
  await expect(input(page, "pause_mining_for_quick_generation")).toBeDisabled();
  await expect(form(page).locator('[data-access-fact="photo"]')).toHaveText("Нет доступа");
  const sent = page.waitForRequest(request => request.method() === "POST" && request.url().endsWith("/admin/invites"));
  await page.locator("[data-invite-submit]").click(); const values = new URLSearchParams((await sent).postData());
  expect(values.get("queue_priority")).toBe("on"); expect(values.get("grant_train_image_lora")).toBe("on"); expect(values.has("pause_mining_for_quick_generation")).toBe(false);
  await expect(form(page).locator('[data-access-fact="priority"]')).toHaveText("Разрешено");
  await expect(page.locator("[data-invite-submit]")).toContainText("Создать приглашение");
});

test("inactive video limits are retained and invalid values remain reachable", async ({ page }) => {
  await open(page); await preset(page, "photo-video"); await bounded(page, "video_generation_daily", 2);
  await input(page, "grant_video").uncheck(); await expect(input(page, "video_generation_daily_limit")).not.toBeVisible();
  await page.locator("[data-invite-submit]").click(); await expect(page.locator("[data-invite-submit]")).toContainText("Создать приглашение");
  await input(page, "grant_video").check(); await expect(input(page, "video_generation_daily_limit")).toHaveValue("2");
  await input(page, "video_generation_daily_limit").fill("0"); await input(page, "grant_video").uncheck();
  await expect(input(page, "video_generation_daily_limit")).toBeVisible(); await expect(input(page, "video_generation_daily_limit")).toHaveValue("0");
  await input(page, "video_generation_daily_limit").fill("3"); await expect(input(page, "video_generation_daily_limit")).not.toBeVisible();
});

test("saved templates paginate, apply explicitly, preserve conflicts and delete", async ({ page }, info) => {
  await open(page); await preset(page, "photo-video");
  await page.locator("[data-template-save-area] summary").click();
  const name = `Фото и видео ${info.project.name} ${Date.now()} ` + "согласованные лимиты ".repeat(2);
  await page.locator("[data-template-name]").fill(name.slice(0, 80));
  await page.locator("[data-template-save]").click(); await expect(page.locator("[data-template-status]")).toHaveText("Шаблон сохранён.");
  const id = await input(page, "selected_template_id").inputValue(); expect(BigInt(id)).toBeGreaterThan(9007199254740991n);
  await page.locator("[data-template-open]").click(); await expect(page.locator("[data-template-list] .access-template-row")).toHaveCount(50);
  await page.locator("[data-template-next]").click(); await expect(page.locator("[data-template-count]")).toContainText("51–");
  await page.locator("[data-template-search]").fill(name.slice(0, 80)); await page.locator("[data-template-search-form]").getByRole("button", { name: "Найти", exact: true }).click();
  await expect(page.locator("[data-template-list] .access-template-row")).toHaveCount(1);
  await expectFocusInside(page, "[data-template-dialog]"); await page.screenshot({ path: info.outputPath("saved-templates.png") });
  await page.locator("[data-template-list]").getByRole("button", { name: "Выбрать", exact: true }).click();
  await expect(page.locator("[data-template-dialog]")).not.toBeVisible();
  await expect(page.locator("[data-template-apply]")).toBeFocused();
  await input(page, "grant_video").uncheck(); await expect(input(page, "grant_video")).not.toBeChecked();
  await page.locator("[data-template-apply]").click(); await expect(input(page, "grant_video")).toBeChecked();
  await bounded(page, "image_generation_daily", 17);
  await page.route("**/admin/invite-templates", async route => {
    if (route.request().method() === "POST" && new URLSearchParams(route.request().postData()).get("action") === "save") return route.fulfill({ status: 409, json: { error: "Шаблон уже изменён. Поля не сохранены." } });
    return route.continue();
  });
  await page.locator("[data-template-update]").click(); await expect(page.locator("[data-template-status]")).toContainText("уже изменён");
  await expect(input(page, "image_generation_daily_limit")).toHaveValue("17");
  await page.unroute("**/admin/invite-templates");
  await page.locator("[data-template-open]").click(); await expect(page.locator("[data-template-list] .access-template-row")).toHaveCount(1);
  page.once("dialog", dialog => dialog.accept()); await page.locator("[data-template-list]").getByRole("button", { name: /Удалить шаблон/ }).click();
  await expect(page.locator("[data-template-list-status]")).toHaveText("Шаблоны не найдены.");
  await page.keyboard.press("Escape"); await expect(input(page, "image_generation_daily_limit")).toHaveValue("17");
  await expect(page.locator("[data-template-update]")).toBeDisabled();
});

test("late template lookup after closing the picker does not change the form", async ({ page }) => {
  await open(page);
  let release; const gate = new Promise(resolve => { release = resolve; }); let started; const begun = new Promise(resolve => { started = resolve; });
  await page.route("**/admin/invite-templates?id=*", async route => { started(); await gate; await route.continue().catch(() => {}); });
  await page.locator("[data-template-open]").click(); await expect(page.locator("[data-template-list] .access-template-row")).toHaveCount(50);
  await page.locator("[data-template-list]").getByRole("button", { name: "Выбрать", exact: true }).first().click(); await begun;
  await page.locator("[data-template-close]").click(); await bounded(page, "image_generation_daily", 19); release();
  await expect(input(page, "image_generation_daily_limit")).toHaveValue("19"); await expect(page.locator("[data-template-choice]")).toHaveValue("custom");
});

test("failed list and lost save response leave the editor usable", async ({ page }) => {
  await open(page); await page.route("**/admin/invite-templates?*", route => route.fulfill({ status: 503, json: { error: "Список временно недоступен" } }));
  await page.locator("[data-template-open]").click(); await expect(page.locator("[data-template-list-status]")).toHaveText("Список временно недоступен");
  await page.keyboard.press("Escape"); await expect(page.locator("[data-template-open]")).toBeFocused();
  await page.locator("[data-template-save-area] summary").click(); await page.locator("[data-template-name]").fill("Ошибка сети");
  await bounded(page, "image_generation_daily", 23); await page.route("**/admin/invite-templates", route => route.abort("failed"));
  await page.locator("[data-template-save]").click(); await expect(page.locator("[data-template-status]")).toContainText("Проверьте сохранённые шаблоны");
  await expect(input(page, "image_generation_daily_limit")).toHaveValue("23"); await expect(page.locator("[data-template-save]")).toBeEnabled();
});

test("without JavaScript the server rechecks changed settings before creation", async ({ browser, baseURL }, info) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false, viewport: info.project.use.viewport });
  const page = await context.newPage(); await page.goto("/admin/invites");
  await page.locator("[data-invite-submit]").click(); await expect(page.locator("[data-invite-submit]")).toContainText("Создать приглашение");
  await input(page, "grant_video").check(); await page.locator("[data-invite-submit]").click();
  await expect(page.locator("[data-invite-submit]")).toContainText("Создать приглашение");
  await expect(form(page).locator('[data-access-fact="video"]')).toContainText("без ограничения");
  await expect(page.locator(".access-workspace [role=alert]")).toHaveCount(0);
  await page.locator("[data-invite-submit]").click(); await expect(page.locator(".access-workspace [role=alert]")).toContainText("создание настоящих приглашений отключено");
  await context.close();
});

test("320px controls and summary stay reachable", async ({ page }, info) => {
  test.skip(info.project.name !== "mobile-390", "single narrow-width acceptance");
  await page.setViewportSize({ width: 320, height: 640 }); await open(page); await preset(page, "training");
  await input(page, "grant_quick_generation").uncheck(); await input(page, "queue_priority").check();
  await assertNoViewportOverflow(page, "320px invitation");
  const targets = await page.locator(".access-workspace .ui-choice").evaluateAll(rows => rows.filter(row => row.getBoundingClientRect().height > 0).map(row => row.getBoundingClientRect().height));
  expect(targets.every(height => height >= 44)).toBe(true);
  await page.locator("[data-invite-submit]").click(); await settlePage(page);
  await page.locator("[data-invite-submit]").scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("summary-320.png") });
  await expect(page.locator("[data-invite-submit]")).toBeInViewport();
  await page.locator("[data-template-open]").click(); await expect(page.locator("[data-template-list] .access-template-row")).toHaveCount(50);
  const violations = (await new AxeBuilder({ page }).include("[data-template-dialog]").withTags(["wcag2a", "wcag2aa", "wcag21aa"]).analyze()).violations;
  expect(violations).toEqual([]); await page.screenshot({ path: info.outputPath("picker-320.png") });
});
