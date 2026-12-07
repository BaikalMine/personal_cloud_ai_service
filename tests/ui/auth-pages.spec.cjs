const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");
const surfaces = [
  ["login", "Вход", 200], ["invite", "Создание аккаунта", 200],
  ["forbidden", "Доступ запрещён", 403], ["not-found", "Страница не найдена", 404], ["bad-gateway", "Сервис недоступен", 502],
];
async function open(page, name, query = "") {
  await installPreviewClock(page);
  const response = await page.goto("/preview/" + name + query);
  await settlePage(page);
  await expect(page.locator("main h1")).toHaveCount(1);
  return response;
}
for (const [name, title, status] of surfaces) {
  for (const theme of ["light", "dark"]) test(name + " " + theme + " layout and accessibility", async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: theme });
    const response = await open(page, name);
    expect(response.status()).toBe(status);
    await expect(page.locator("main h1")).toHaveText(title);
    await expect(page.locator("main svg")).not.toHaveCount(0);
    const axe = await new AxeBuilder({ page }).include("main").analyze();
    expect(axe.violations.filter(v => ["critical", "serious"].includes(v.impact))).toEqual([]);
    await assertNoViewportOverflow(page, name + " " + theme);
    await page.screenshot({ path: info.outputPath(name + "-" + theme + ".png"), fullPage: true });
    if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") await expect(page).toHaveScreenshot(name + "-" + theme + ".png", { fullPage: true });
  });
}
test("auth themes persist between forms and password visibility is explicit", async ({ page }) => {
  await open(page, "login");
  await page.getByRole("combobox", { name: "Цветовая тема" }).selectOption("light");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await page.getByLabel("Пароль", { exact: true }).fill("private-preview-secret");
  await page.getByRole("button", { name: "Показать пароль" }).click();
  await expect(page.getByLabel("Пароль", { exact: true })).toHaveAttribute("type", "text");
  await expect(page.getByRole("button", { name: "Скрыть пароль" })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "Скрыть пароль" }).click();
  await expect(page.getByLabel("Пароль", { exact: true })).toHaveAttribute("type", "password");
  const stored = await page.evaluate(() => JSON.stringify({ local: { ...localStorage }, session: { ...sessionStorage } }));
  expect(stored).not.toContain("private-preview-secret");
  await open(page, "invite");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await page.getByRole("combobox", { name: "Цветовая тема" }).selectOption("dark");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
});
test("failed login keeps identity and next but never echoes a password", async ({ page }) => {
  await open(page, "login", "?next=" + encodeURIComponent("/generate?draft=kept"));
  await page.getByLabel("Логин или e-mail").fill("wrong@example.com");
  await page.getByLabel("Пароль", { exact: true }).fill("not-the-password");
  const response = page.waitForResponse(r => r.url().endsWith("/login") && r.request().method() === "POST");
  await page.getByRole("button", { name: "Войти", exact: true }).click();
  expect(await (await response).text()).not.toContain("not-the-password");
  await expect(page.getByLabel("Логин или e-mail")).toHaveValue("wrong@example.com");
  await expect(page.locator('[name="next"]')).toHaveValue("/generate?draft=kept");
  await expect(page.getByLabel("Пароль", { exact: true })).toHaveValue("");
  await expect(page.getByRole("alert")).toContainText("Неверный логин или пароль");
  await page.getByRole("alert").getByRole("link").click();
  await expect(page.getByLabel("Логин или e-mail")).toBeFocused();
});
test("native login blocks duplicate submissions while pending", async ({ page }) => {
  await open(page, "login");
  await page.getByLabel("Логин или e-mail").fill("demo");
  await page.getByLabel("Пароль", { exact: true }).fill("preview-password");
  let release; const hold = new Promise(resolve => release = resolve), requests = [];
  await page.route("**/login", async route => {
    if (route.request().method() !== "POST") return route.continue();
    requests.push(route.request().postData()); await hold; await route.continue();
  });
  expect(await page.evaluate(() => {
    const form = document.querySelector("[data-auth-form]"), button = form.querySelector('[type="submit"]');
    form.requestSubmit(button); form.requestSubmit(button);
    return form.getAttribute("aria-busy");
  })).toBe("true");
  await expect.poll(() => requests.length).toBe(1);
  expect(new URLSearchParams(requests[0]).get("login")).toBe("demo");
  release();
  await expect(page).toHaveURL(/\/preview\/profile$/);
});
test("invite shows separate deadlines and normalized rights", async ({ page }) => {
  await open(page, "invite");
  await expect(page.locator(".entry-dates")).toContainText("03.09.2026 07:14 UTC");
  await expect(page.locator(".entry-dates")).toContainText("после регистрации");
  await page.getByText("Права и лимиты", { exact: true }).click();
  await expect(page.locator(".entry-capabilities")).toContainText("Обучение LoRA");
  await expect(page.locator(".entry-limits")).toContainText("Изображения в сутки");
  await expect(page.locator(".entry-limits")).toContainText("Повышенный");
  await open(page, "invite", "?scenario=training");
  await page.getByText("Права и лимиты", { exact: true }).click();
  await expect(page.locator(".entry-capabilities")).toContainText("Обучение LoRA");
  await expect(page.locator(".entry-capabilities")).not.toContainText("Видео");
  await expect(page.locator(".entry-capabilities")).not.toContainText("Расширенные настройки");
  await expect(page.locator(".entry-capabilities")).not.toContainText("Пауза майнинга");
  await open(page, "invite", "?scenario=unlimited");
  await page.getByText("Права и лимиты", { exact: true }).click();
  await expect(page.locator(".entry-limits")).toContainText("Без ограничения");
});
test("invite conflict retains fields and grants beside the field error", async ({ page }) => {
  await open(page, "invite");
  await page.getByLabel("Логин", { exact: true }).fill("taken");
  await page.getByLabel("E-mail", { exact: true }).fill("person@example.com");
  await page.getByLabel("Пароль", { exact: true }).fill("private-preview-secret");
  const response = page.waitForResponse(r => r.request().method() === "POST");
  await page.getByRole("button", { name: "Создать аккаунт" }).click();
  expect(await (await response).text()).not.toContain("private-preview-secret");
  await expect(page.getByLabel("Логин", { exact: true })).toHaveValue("taken");
  await expect(page.getByLabel("E-mail", { exact: true })).toHaveValue("person@example.com");
  await expect(page.getByLabel("Логин", { exact: true })).toHaveAttribute("aria-invalid", "true");
  await expect(page.locator(".entry-dates")).toContainText("03.09.2026");
  await page.getByRole("alert").getByRole("link").click();
  await expect(page.getByLabel("Логин", { exact: true })).toBeFocused();
});
test("invalid unavailable and unknown registration results have safe next actions", async ({ page }) => {
  await open(page, "invite", "?scenario=invalid");
  await expect(page.getByRole("button", { name: "Создать аккаунт" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Перейти ко входу" })).toBeVisible();
  await open(page, "invite", "?scenario=unavailable");
  await page.getByRole("link", { name: "Проверить приглашение" }).click();
  await expect(page.getByRole("button", { name: "Создать аккаунт" })).toBeEnabled();
  await open(page, "invite", "?scenario=uncertain");
  await expect(page.getByLabel("Логин", { exact: true })).toHaveValue("saved-name");
  await expect(page.getByRole("button", { name: "Создать аккаунт" })).toBeDisabled();
});
test("auth long errors reflow and controls survive reduced viewport", async ({ page }) => {
  for (const name of ["login", "invite"]) {
    await open(page, name, "?scenario=long");
    for (const width of [320, 640, 1280]) { await page.setViewportSize({ width, height: 700 }); await assertNoViewportOverflow(page, name + " long"); }
    await page.evaluate(() => document.documentElement.style.zoom = "2");
    await assertNoViewportOverflow(page, name + " zoom");
    await page.evaluate(() => document.documentElement.style.zoom = "");
    await page.setViewportSize({ width: 390, height: 420 });
    await page.getByLabel("Пароль", { exact: true }).focus();
    await expect(page.getByLabel("Пароль", { exact: true })).toBeInViewport();
  }
});
test("error back preserves the form and does not submit it", async ({ page }) => {
  await open(page, "login");
  await page.getByLabel("Логин или e-mail").fill("preserved-draft@example.com");
  await page.evaluate(() => {
    const link = document.createElement("a"); link.href = "/preview/not-found?anonymous=1"; link.textContent = "missing"; document.querySelector("main").append(link); link.click();
  });
  await expect(page.locator("main h1")).toHaveText("Страница не найдена");
  await page.getByRole("button", { name: "Назад", exact: true }).click();
  await expect(page.getByLabel("Логин или e-mail")).toHaveValue("preserved-draft@example.com");
});
test("502 retry uses navigation, never repeats the failed POST", async ({ page }) => {
  await open(page, "bad-gateway");
  expect(await page.getByRole("link", { name: "Повторить подключение" }).getAttribute("href")).toBe("/preview/service");
  const requests = [];
  page.on("request", request => { if (request.method() === "POST") requests.push(request.url()); });
  await page.evaluate(() => { const form = document.createElement("form"); form.method = "post"; form.action = "/preview/bad-gateway"; document.body.append(form); form.submit(); });
  await expect(page.getByRole("link", { name: "Проверить сервис" })).toBeVisible();
  await expect(page.locator("main")).toContainText("мог быть обработан");
  await page.getByRole("link", { name: "Проверить сервис" }).click();
  await expect(page).toHaveURL(/\/preview\/service$/);
  expect(requests).toHaveLength(1);
});
for (const invite of [false, true]) test((invite ? "invite" : "login") + " works without JavaScript", async ({ browser }, info) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: info.project.use.viewport, locale: "ru-RU", reducedMotion: "reduce" });
  const page = await context.newPage();
  await page.goto((process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080") + "/preview/" + (invite ? "invite" : "login"));
  if (invite) {
    await page.getByText("Права и лимиты", { exact: true }).click();
    await expect(page.locator(".entry-limits")).toContainText("Видео в сутки");
    await page.getByLabel("Логин", { exact: true }).fill("new-user");
    await page.getByLabel("Пароль", { exact: true }).fill("preview-password");
    await page.getByRole("button", { name: "Создать аккаунт" }).click();
    await expect(page).toHaveURL(/\/login$/);
  } else {
    await page.getByLabel("Логин или e-mail").fill("demo");
    await page.getByLabel("Пароль", { exact: true }).fill("preview-password");
    await page.getByRole("button", { name: "Войти", exact: true }).click();
    await expect(page).toHaveURL(/\/preview\/profile$/);
  }
  await context.close();
});
