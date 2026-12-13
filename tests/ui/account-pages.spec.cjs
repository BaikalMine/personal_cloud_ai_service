const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

const surfaces = [
  ["profile", "/account/profile", "Профиль"],
  ["notifications", "/account/profile?tab=notifications", "Уведомления"],
  ["access", "/account/profile?tab=access", "Доступ и лимиты"],
  ["password", "/account/password", "Смена пароля"],
  ["sessions", "/account/sessions", "Активные сессии"],
];
async function open(page, path, scenario) {
  await installPreviewClock(page);
  await page.goto(path + (scenario === undefined ? "" : (path.includes("?") ? "&" : "?") + "scenario=" + scenario));
  await settlePage(page);
}
for (const [name, path, title] of surfaces) for (const theme of ["light", "dark"]) {
  test(name + " " + theme + " layout and accessibility", async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: theme }); await open(page, path);
    await expect(page.locator("main h1")).toHaveText(title);
    await expect(page.locator(".account-tabs a")).toHaveCount(5);
    await expect(page.locator(".account-tabs [aria-current=page]")).toHaveCount(1);
    await expect(page.locator("main svg")).not.toHaveCount(0);
    const axe = await new AxeBuilder({ page }).include("main").analyze();
    expect(axe.violations.filter(v => ["critical", "serious"].includes(v.impact))).toEqual([]);
    await assertNoViewportOverflow(page, name + " " + theme);
    await page.screenshot({ path: info.outputPath(name + "-" + theme + ".png"), fullPage: true });
    if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") await expect(page).toHaveScreenshot(name + "-" + theme + ".png", { fullPage: true });
  });
}

test("profile keeps submitted fields after conflict and saves with native redirect", async ({ page }) => {
  await open(page, "/account/profile");
  await page.getByLabel("Логин", { exact: true }).fill("taken");
  await page.getByLabel("E-mail", { exact: true }).fill("new@example.com");
  await page.getByRole("button", { name: "Сохранить профиль" }).click();
  await expect(page.getByLabel("Логин", { exact: true })).toHaveValue("taken");
  await expect(page.getByLabel("E-mail", { exact: true })).toHaveValue("new@example.com");
  await expect(page.getByLabel("Логин", { exact: true })).toHaveAttribute("aria-invalid", "true");
  await page.locator("#profile-username-error a").click(); await expect(page.getByLabel("Логин", { exact: true })).toBeFocused();
  await page.getByLabel("Логин", { exact: true }).fill("renamed-admin");
  await page.getByRole("button", { name: "Сохранить профиль" }).click();
  await expect(page).toHaveURL(/\/account\/profile\?updated=1$/);
  await expect(page.getByLabel("Логин", { exact: true })).toHaveValue("renamed-admin");
  await page.reload(); await expect(page.getByLabel("E-mail", { exact: true })).toHaveValue("new@example.com");
});

test("ordinary user has read-only login, effective access, quotas and deadline", async ({ page }) => {
  await open(page, "/account/profile", "limited");
  await expect(page.getByLabel("Логин", { exact: true })).toHaveAttribute("readonly", "");
  await page.locator(".account-tabs").getByRole("link", { name: "Доступ и лимиты" }).click();
  await expect(page.locator(".account-capabilities")).toContainText("720p");
  await expect(page.locator(".account-capabilities")).toContainText("Обучение LoRA");
  await expect(page.locator(".account-quotas")).toContainText("8 из 12");
  await expect(page.locator(".account-quotas")).toContainText("32 из 50");
  const deadline = page.locator("[data-account-deadline]").first();
  await expect(deadline).toHaveAttribute("datetime", /^2026-09-08T07:14:/);
  await expect(deadline).toContainText(await deadline.evaluate(el =>
    new Intl.DateTimeFormat("ru-RU", { dateStyle: "medium", timeStyle: "medium" }).format(new Date(el.dateTime))));
  await expect(page.locator('form[action="/account/generation-mining"]')).toHaveCount(0);
  await open(page, "/account/profile?tab=access", "no-access");
  await expect(page.locator(".account-capabilities li")).toHaveCount(0);
  await expect(page.locator("main")).toContainText("Генерация фото и видео не назначена");
});

test("theme and sensitive-view settings persist without touching application themes", async ({ page }) => {
  await open(page, "/account/profile");
  await page.locator("main").getByRole("combobox", { name: "Тема оформления" }).selectOption("light");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  const sensitive = page.locator("main [data-sensitive-toggle]"); await sensitive.check();
  await expect(page.locator("body")).toHaveClass(/show-sensitive-content/);
  await page.locator(".account-tabs").getByRole("link", { name: "Пароль", exact: true }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await page.locator(".account-tabs").getByRole("link", { name: "Профиль", exact: true }).click();
  await expect(sensitive).toBeChecked();
  await page.locator("main").getByRole("combobox", { name: "Тема оформления" }).selectOption("system");
  await page.emulateMedia({ colorScheme: "dark" }); await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
});

test("notification preferences save independently with browser permission denied", async ({ page }) => {
  await page.addInitScript(() => { Object.defineProperty(window, "Notification", { configurable: true, value: Object.assign(function(){}, { permission: "denied", requestPermission: async () => "denied" }) }); });
  await open(page, "/account/profile?tab=notifications");
  await page.locator('[name="success_enabled"]').uncheck();
  await page.locator('[name="browser_enabled"]').click();
  await expect(page.locator('[name="browser_enabled"]')).not.toBeChecked();
  await page.getByRole("button", { name: "Сохранить настройки" }).click();
  await expect(page).toHaveURL(/notifications_updated=1/);
  await expect(page.locator('[name="success_enabled"]')).not.toBeChecked();
  await expect(page.locator('[name="in_app_enabled"]')).toBeChecked();
  await page.locator('[name="in_app_enabled"]').uncheck(); await expect(page.locator('[name="browser_enabled"]')).toBeDisabled();
});

test("password controls are independent and rejected values are not echoed", async ({ page }) => {
  await open(page, "/account/password");
  await expect(page.locator("[data-account-password-toggle]")).toHaveCount(3);
  await page.getByLabel("Текущий пароль", { exact: true }).fill("wrong-private-value");
  await page.getByLabel("Новый пароль", { exact: true }).fill("new-private-value");
  await page.getByLabel("Повторите новый пароль", { exact: true }).fill("new-private-value");
  await page.getByRole("button", { name: "Показать новый пароль", exact: true }).click();
  await expect(page.getByLabel("Новый пароль", { exact: true })).toHaveAttribute("type", "text");
  await expect(page.getByLabel("Текущий пароль", { exact: true })).toHaveAttribute("type", "password");
  const response = page.waitForResponse(r => r.request().method() === "POST" && r.url().includes("/account/password"));
  await page.getByRole("button", { name: "Сохранить новый пароль" }).click();
  const body = await (await response).text(); expect(body).not.toContain("wrong-private-value"); expect(body).not.toContain("new-private-value");
  await expect(page.getByLabel("Текущий пароль", { exact: true })).toHaveAttribute("aria-invalid", "true");
  for (const input of await page.locator('main input[type="password"]').all()) await expect(input).toHaveValue("");
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage }))).not.toContain("private-value");
});

test("native submit is sent once and password change leads to sessions state", async ({ page }) => {
  await open(page, "/account/password");
  await page.getByLabel("Текущий пароль", { exact: true }).fill("preview-password");
  await page.getByLabel("Новый пароль", { exact: true }).fill("new-preview-password");
  await page.getByLabel("Повторите новый пароль", { exact: true }).fill("new-preview-password");
  let release; const hold = new Promise(resolve => release = resolve), requests = [];
  await page.route("**/account/password", async route => { if (route.request().method() !== "POST") return route.continue(); requests.push(route.request().postData()); await hold; await route.continue(); });
  expect(await page.evaluate(() => { const form = document.querySelector("[data-account-form]"), button = form.querySelector('[type="submit"]'); form.requestSubmit(button); form.requestSubmit(button); return form.getAttribute("aria-busy"); })).toBe("true");
  await expect.poll(() => requests.length).toBe(1); release();
  await expect(page).toHaveURL(/\/account\/password\?updated=1$/);
  await page.locator(".account-tabs").getByRole("link", { name: "Сессии" }).click();
  await expect(page.locator(".account-session-table tbody tr")).toHaveCount(1);
  await expect(page.locator(".account-session-table tbody")).toContainText("Этот браузер");
});

test("session paging, literal search, confirmation cancellation and scoped revoke", async ({ page }) => {
  await open(page, "/account/sessions", "many");
  await expect(page.locator(".account-session-table tbody tr")).toHaveCount(50);
  await expect(page.locator(".account-pagination")).toContainText("1–50 из 107");
  await page.getByRole("link", { name: "Далее", exact: true }).click();
  await expect(page.locator(".account-pagination")).toContainText("51–100 из 107");
  await page.getByRole("link", { name: "Далее", exact: true }).click(); await expect(page.locator(".account-session-table tbody tr")).toHaveCount(7);
  await open(page, "/account/sessions", "");
  await page.getByRole("button", { name: "Завершить сессию #68", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Подтвердите действие" });
  await expect(dialog).toBeVisible(); await expect(dialog.getByRole("button", { name: "Отмена" })).toBeFocused();
  await dialog.getByRole("button", { name: "Отмена" }).click(); await expect(page.locator(".account-session-table tbody tr")).toHaveCount(2);
  await page.getByRole("button", { name: "Завершить сессию #68", exact: true }).click();
  await dialog.getByRole("button", { name: "Подтвердить", exact: true }).click();
  await expect(page.locator(".account-session-table tbody tr")).toHaveCount(1);
  await expect(page.getByRole("button", { name: "Завершить сессию #71", exact: true })).toHaveCount(0);
  await expect(page.getByLabel("IP или устройство")).toBeHidden();
  await page.getByText("Поиск и фильтры сессий").click();
  await page.getByLabel("IP или устройство").fill("not-found%_"); await page.getByRole("button", { name: "Применить", exact: true }).click();
  await expect(page.locator("main")).toContainText("Подходящих сессий нет");
  await expect(page.getByLabel("IP или устройство")).toHaveValue("not-found%_");
});

test("unknown reads and writes never become empty or successful states", async ({ page }) => {
  for (const path of ["/account/profile?tab=notifications", "/account/profile?tab=access", "/account/sessions"]) {
    await open(page, path, "unavailable"); await expect(page.locator("main [role=alert]").first()).toBeVisible();
    await expect(page.locator("main")).not.toContainText("Подходящих сессий нет");
    await expect(page.locator("main .account-quotas")).toHaveCount(0);
  }
  await open(page, "/account/profile", "uncertain"); await expect(page.getByRole("button", { name: "Сохранить профиль" })).toBeDisabled();
  await expect(page.getByRole("link", { name: "Обновить данные", exact: true })).toHaveAttribute("href", "/account/profile");
  await open(page, "/account/password", "uncertain"); await expect(page.getByRole("button", { name: "Сохранить новый пароль" })).toBeDisabled();
  await expect(page.getByRole("link", { name: "Проверить вход" })).toHaveAttribute("href", /\/login\?next=/);
});

test("long devices and errors reflow at 320px and 200 percent zoom", async ({ page }) => {
  for (const path of ["/account/profile", "/account/sessions"]) {
    await open(page, path, "long");
    if (path.endsWith("sessions")) await page.locator(".account-session-table details").last().locator("summary").click();
    for (const width of [320, 640, 1280]) { await page.setViewportSize({ width, height: 800 }); await assertNoViewportOverflow(page, path + " long"); }
    await page.evaluate(() => document.documentElement.style.zoom = "2"); await assertNoViewportOverflow(page, path + " zoom");
    await page.evaluate(() => document.documentElement.style.zoom = "");
  }
});

test("account forms, theme and explicit revoke work without JavaScript", async ({ browser }, info) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: info.project.use.viewport, locale: "ru-RU", reducedMotion: "reduce" });
  const page = await context.newPage(), base = process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080";
  await page.goto(base + "/account/profile");
  await page.getByLabel("E-mail", { exact: true }).fill("noscript@example.com"); await page.getByRole("button", { name: "Сохранить профиль" }).click();
  await expect(page.getByLabel("E-mail", { exact: true })).toHaveValue("noscript@example.com");
  await page.getByRole("combobox", { name: "Тема оформления" }).selectOption("light"); await page.getByRole("button", { name: "Сохранить тему", exact: true }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await page.locator(".account-tabs").getByRole("link", { name: "Сессии" }).click();
  const form = page.locator('form:has([name="session_id"][value="68"])');
  await expect(form.locator('[name="confirm_revoke"]')).toBeVisible(); await form.getByRole("button").click();
  await expect(page.locator(".account-session-table tbody tr")).toHaveCount(2);
  await form.locator('[name="confirm_revoke"]').check(); await form.getByRole("button").click();
  await expect(page.locator(".account-session-table tbody tr")).toHaveCount(1);
  await context.close();
});
