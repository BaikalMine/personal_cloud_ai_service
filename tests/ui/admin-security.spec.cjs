const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

async function open(page, kind, query = "") {
  await installPreviewClock(page);
  await page.goto("/preview/" + (kind === "audit" ? "audit" : "admin-sessions") + (query ? "?" + query : ""));
  await settlePage(page);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(kind === "audit" ? "Журнал аудита" : "Сессии");
}

for (const kind of ["audit", "sessions"]) {
  for (const theme of ["light", "dark"]) test(kind + " " + theme + " layout and accessibility", async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: theme }); await open(page, kind);
    await expect(page.locator(".security-table tbody tr")).toHaveCount(3);
    await expect(page.locator("main svg")).not.toHaveCount(0);
    const a11y = await new AxeBuilder({ page }).include("main").analyze();
    expect(a11y.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
    await assertNoViewportOverflow(page, kind + " " + theme);
    await page.screenshot({ path: info.outputPath(kind + "-" + theme + ".png"), fullPage: true });
    if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") {
      await expect(page).toHaveScreenshot(kind + "-" + theme + ".png", { fullPage: true });
    }
  });
  test(kind + " pagination exceeds the old limit and preserves filters", async ({ page }) => {
    await open(page, kind, "q=bulk");
    await expect(page.locator(".security-table tbody tr")).toHaveCount(50);
    await page.getByRole("link", { name: "Последняя страница", exact: true }).click();
    await expect(page).toHaveURL(new RegExp("offset=" + (kind === "audit" ? "250" : "200")));
    await expect(page.locator(".security-table tbody tr")).toHaveCount(kind === "audit" ? 17 : 37);
    expect(new URL(page.url()).searchParams.get("q")).toBe("bulk");
    await page.getByRole("link", { name: "Предыдущая страница", exact: true }).click();
    await expect(page.locator(".security-table tbody tr")).toHaveCount(50);
    await page.getByRole("link", { name: "Первая страница", exact: true }).click();
    expect(new URL(page.url()).searchParams.has("offset")).toBe(false);
  });
  test(kind + " empty error and retry states", async ({ page }) => {
    await open(page, kind, "scenario=empty");
    await expect(page.locator(".security-empty")).toBeVisible();
    await expect(page.locator(".security-table")).toHaveCount(0);
    await open(page, kind, "scenario=error");
    await expect(page.getByRole("alert")).toBeVisible();
    await expect(page.locator(".security-table")).toHaveCount(0);
    await page.getByRole("link", { name: "Повторить", exact: true }).click();
    await expect(page.locator(".security-table tbody tr")).toHaveCount(3);
  });
  test(kind + " long details keyboard and reflow", async ({ page }, info) => {
    await open(page, kind, "scenario=long");
    const summary = page.locator(".security-details summary").first();
    await summary.focus(); await page.keyboard.press("Enter");
    await expect(page.locator(".security-details").first()).toHaveAttribute("open", "");
    await expect(page.locator(".security-details").first()).toContainText(kind === "audit" ? "<script>never()</script>" : "LongDeviceWithoutSpaces");
    expect(await page.evaluate(() => typeof window.never)).toBe("undefined");
    for (const width of [320, 640, 1280]) { await page.setViewportSize({ width, height: 900 }); await assertNoViewportOverflow(page, kind + " " + width); }
    await page.evaluate(() => { document.documentElement.style.zoom = "2"; });
    await assertNoViewportOverflow(page, kind + " zoom");
    await page.evaluate(() => { document.documentElement.style.zoom = ""; document.activeElement?.blur(); window.scrollTo(0, 0); });
    await page.screenshot({ path: info.outputPath(kind + "-long-details.png"), fullPage: true });
  });
}

test("audit native filters keep the cutoff and export the whole journal", async ({ page }) => {
  await open(page, "audit");
  const cutoff = await page.locator('[name="before"]').inputValue();
  await page.locator(".security-filter-options summary").click();
  await page.getByLabel("Действие", { exact: true }).selectOption("session_revoked");
  await page.getByLabel("Объект", { exact: true }).selectOption("session");
  await page.getByLabel("С даты, UTC", { exact: true }).fill("2026-09-01");
  await page.getByLabel("По дату, UTC", { exact: true }).fill("2026-09-01");
  await page.getByRole("button", { name: "Применить", exact: true }).click();
  await expect(page.locator(".security-table tbody tr")).toHaveCount(1);
  expect(new URL(page.url()).searchParams.get("before")).toBe(cutoff);
  await expect(page.locator(".security-filter-options")).toHaveAttribute("open", "");
  const href = await page.getByRole("link", { name: "Весь журнал CSV" }).getAttribute("href");
  expect([...new URL(href, page.url()).searchParams.keys()]).toEqual(["before"]);
  const downloaded = page.waitForEvent("download");
  await page.getByRole("link", { name: "Весь журнал CSV" }).click();
  const download = await downloaded; expect(download.suggestedFilename()).toMatch(/\.csv$/);
  const stream = await download.createReadStream(); const chunks = [];
  for await (const chunk of stream) chunks.push(chunk);
  const csv = Buffer.concat(chunks).toString("utf8");
  expect(csv.startsWith("\ufeff")).toBe(true); expect(csv).toContain("temporary_users_cleanup"); expect(csv).toContain("9007199254740993");
});

test("session state filters and current-session warning", async ({ page }) => {
  await open(page, "sessions");
  await expect(page.getByText("Текущая сессия", { exact: true })).toBeVisible();
  await page.locator('[data-session-id="71"] button').click();
  await expect(page.locator(".confirm-dialog")).toContainText("ваша текущая сессия");
  await expect(page.locator(".confirm-dialog")).toContainText("войти заново");
  await page.getByRole("button", { name: "Отмена", exact: true }).click();
  await expect(page.locator('[data-session-id="71"] button')).toBeFocused();
  await page.getByLabel("Состояние", { exact: true }).selectOption("inactive");
  await page.getByRole("button", { name: "Применить", exact: true }).click();
  await expect(page.locator(".security-table tbody tr")).toHaveCount(2);
  await expect(page.locator(".security-table")).toContainText("Срок аккаунта истёк");
  await expect(page.locator(".security-table")).toContainText("Аккаунт отключён");
});

test("session confirmation sends one native POST and prevents duplicate submit", async ({ page }) => {
  await open(page, "sessions");
  const writes = []; let release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route("**/admin/sessions/*/revoke?*", async route => {
    writes.push({ method: route.request().method(), body: route.request().postData() });
    await held; await route.continue();
  });
  await page.locator('[data-session-id="72"] button').click();
  await page.getByRole("button", { name: "Отмена", exact: true }).click();
  expect(writes).toHaveLength(0);
  await page.locator('[data-session-id="72"] button').click();
  const state = await page.evaluate(() => {
    document.querySelector(".confirm-dialog .danger").click();
    const form = document.querySelector('[data-revoke-session="72"]');
    form.requestSubmit(form.querySelector("button"));
    return { busy: document.querySelector("[data-session-list]").getAttribute("aria-busy"), confirmed: form.querySelector('[name="confirm_revoke"]').checked };
  });
  expect(state).toEqual({ busy: "true", confirmed: true });
  await expect.poll(() => writes.length).toBe(1);
  expect(writes[0].method).toBe("POST");
  const payload = new URLSearchParams(writes[0].body); expect(payload.get("confirm_revoke")).toBe("1"); expect(payload.has("csrf")).toBe(true);
  release(); await expect(page).toHaveURL(/status=revoked/);
  await expect(page.getByRole("status").filter({ hasText: "Сессия завершена" })).toBeVisible();
});

test("uncertain revoke requires a read before another action", async ({ page }) => {
  await open(page, "sessions", "scenario=uncertain");
  await expect(page.getByRole("status").filter({ hasText: "не подтверждён" })).toBeVisible();
  for (const button of await page.locator("[data-revoke-session] button").all()) await expect(button).toBeDisabled();
  await page.getByRole("link", { name: "Проверить состояние", exact: true }).click();
  await expect(page.locator("[data-revoke-session] button").first()).toBeEnabled();
});

test("restored session page reconciles with a GET and retains filters", async ({ page }) => {
  await open(page, "sessions", "q=rayka&state=all&sort=oldest");
  const requests = [];
  page.on("request", request => { if (request.isNavigationRequest()) requests.push(request); });
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })));
  await expect(page).toHaveURL(/\/admin\/sessions\?/);
  await expect(page.getByLabel("Пользователь, IP или устройство", { exact: true })).toHaveValue("rayka");
  await expect(page.getByLabel("Состояние", { exact: true })).toHaveValue("all");
  await expect(page.getByLabel("Активность", { exact: true })).toHaveValue("oldest");
  expect(requests.map(request => request.method())).toEqual(["GET"]);
});

test("no JavaScript keeps filters details and explicit revoke confirmation", async ({ browser }, info) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: info.project.use.viewport, baseURL: process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080" });
  const page = await context.newPage();
  await page.goto("/preview/admin-sessions");
  const form = page.locator('[data-revoke-session="72"]');
  await expect(form.locator('[name="confirm_revoke"]')).toBeVisible();
  await form.locator("button").click(); await expect(page).toHaveURL(/preview\/admin-sessions/);
  await form.locator('[name="confirm_revoke"]').check(); await form.locator("button").click();
  await expect(page).toHaveURL(/status=revoked/);
  await page.goto("/preview/audit");
  await page.locator(".security-filter-options summary").click();
  await page.locator(".security-details summary").first().click();
  await expect(page.locator(".security-details").first()).toHaveAttribute("open", "");
  await page.getByLabel("Действие", { exact: true }).selectOption("session_revoked");
  await page.getByRole("button", { name: "Применить", exact: true }).click();
  await expect(page.locator(".security-table tbody tr")).toHaveCount(1);
  await context.close();
});
