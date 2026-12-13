const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");
const miner = (page, id = 1) => page.locator(`[data-miner="${id}"]`);
async function open(page, name = "mining", query = "") {
  await installPreviewClock(page); await page.goto("/preview/" + name + query); await settlePage(page);
  await expect(page.locator("[data-resource-page]")).toHaveAttribute("data-resource-state", "ready");
}
async function refresh(page) {
  const response = page.waitForResponse(r => r.url().includes("/admin/resources/overview"));
  await page.getByRole("link", { name: "Обновить состояние", exact: true }).click(); await response;
}
for (const surface of ["mining", "service"]) for (const theme of ["light", "dark"]) {
  test(`resources ${surface} ${theme} layout and accessibility`, async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: theme }); await open(page, surface);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(surface === "mining" ? "Майнинг" : "ComfyUI");
    await expect(page.locator(".resource-gpu-group")).toHaveCount(4);
    await expect(page.locator(".resource-overview")).toContainText("Последняя проверка");
    if (surface === "mining") {
      await expect(miner(page)).toContainText("PID: 22928");
      await expect(miner(page).getByRole("button", { name: "Остановить", exact: true })).toBeEnabled();
      await expect(miner(page, 2).getByRole("button", { name: "Запустить", exact: true })).toBeDisabled();
      await expect(miner(page, 3)).toContainText("Профиль отключён");
    } else {
      await expect(page.getByRole("region", { name: "Управление ComfyUI" }).getByRole("button", { name: "Проверить процесс" })).toBeVisible();
      await expect(page.locator(".resource-totals")).toContainText("516");
      await expect(page.locator(".resource-trend tbody tr")).toHaveCount(3);
    }
    await assertNoViewportOverflow(page, surface + theme);
    const a11y = await new AxeBuilder({ page }).include("main").analyze();
    expect(a11y.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
    await page.screenshot({ path: info.outputPath(`${surface}-${theme}.png`), fullPage: true });
    if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") {
      await expect(page).toHaveScreenshot(`${surface}-${theme}.png`, { fullPage: true });
    }
  });
}

test("mining refresh preserves input, original confirmation and one accepted POST", async ({ page }) => {
  await open(page);
  const row = miner(page); await row.locator("summary").click();
  await row.getByLabel("Ссылка на ZIP-релиз").fill("https://example.com/miner.zip");
  await row.getByLabel("SHA-256 ZIP-архива").fill("a".repeat(64));
  await row.evaluate(node => { window.originalUpdate = node.querySelector(".resource-update-form"); });
  await refresh(page);
  await expect(row.getByLabel("Ссылка на ZIP-релиз")).toHaveValue("https://example.com/miner.zip");
  expect(await row.evaluate(node => node.querySelector(".resource-update-form") === window.originalUpdate)).toBe(true);
  let release, waiting = false; const writes = [];
  await page.route("**/admin/resources/overview**", async route => { const response = await route.fetch(); waiting = true; await new Promise(r => { release = r; }); await route.fulfill({ response }); });
  page.on("request", r => { if (r.method() === "POST") writes.push(r); });
  await page.getByRole("link", { name: "Обновить состояние" }).click();
  await expect.poll(() => waiting).toBe(true);
  await row.getByRole("button", { name: "Обновить майнер", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeVisible(); release();
  await expect(page.locator("[data-resource-page]")).toHaveAttribute("data-resource-state", "deferred");
  await page.unroute("**/admin/resources/overview**");
  await page.getByRole("button", { name: "Отмена", exact: true }).click();
  await expect(page.locator("[data-resource-page]")).toHaveAttribute("data-resource-state", "ready");
  expect(writes).toHaveLength(0);
  await row.getByRole("button", { name: "Обновить майнер", exact: true }).click();
  await page.getByRole("button", { name: "Подтвердить", exact: true }).click();
  await expect(page.getByRole("status").filter({ hasText: "Майнер обновлён" })).toBeVisible();
  expect(writes).toHaveLength(1); expect(writes[0].postData()).toContain("archive_url=https%3A%2F%2Fexample.com%2Fminer.zip");
});

test("mining update reason renders without JavaScript", async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
  try {
    const page = await context.newPage();
    await page.goto("/preview/mining?scenario=paused");
    const row = miner(page); await row.locator("summary").click();
    const button = row.getByRole("button", { name: "Обновить майнер" });
    const reason = "GPU-задачи «Генерация»: выполняется: 1. Майнинг на паузе: Генерация (резервов GPU: 1).";
    await expect(button).toBeDisabled();
    await expect(button).toHaveAccessibleDescription(reason);
    await expect(row.getByText(reason, { exact:true })).toBeVisible();
  } finally { await context.close(); }
});

test("mining live transitions, offline recovery and configuration change", async ({ page }) => {
  await open(page); let mode = "stopped";
  const row = miner(page); await row.locator("summary").click();
  const update = row.getByRole("button", { name: "Обновить майнер" });
  const note = row.locator("[data-miner-update-reason]");
  await expect(update).toBeEnabled(); await expect(note).toBeHidden();
  await page.getByLabel("Название", { exact: true }).fill("Новый профиль");
  await page.route("**/admin/resources/overview**", async route => {
    if (mode === "offline") return route.fulfill({ status: 503, body: "unavailable" });
    const response = await route.fetch(); const value = await response.json();
    if (mode === "changed") value.profile_version = "other-configuration";
    else { const state = value.profiles[1]; state.running = false; state.start = true; state.stop = false; state.change = true; state.html = state.html.replace("Работает", "Остановлен"); }
    if (mode === "external") {
      Object.assign(value.profiles[1], { start: false, update: false, update_reason: "Работает внешний майнер." });
    }
    await route.fulfill({ json: value });
  });
  await refresh(page); await expect(miner(page).getByRole("button", { name: "Запустить", exact: true })).toBeEnabled();
  await expect(miner(page).getByRole("button", { name: "Остановить", exact: true })).toBeHidden();
  mode = "external"; await refresh(page); await expect(update).toBeDisabled();
  await expect(note).toBeVisible(); await expect(update).toHaveAccessibleDescription("Работает внешний майнер.");
  mode = "offline"; await refresh(page); await expect(page.locator("[data-resource-page]")).toHaveAttribute("data-resource-state", "offline");
  await expect(update).toHaveAccessibleDescription("Не удалось обновить состояние. Повторите проверку.");
  await expect(miner(page).getByRole("button", { name: "Запустить", exact: true })).toBeDisabled();
  await expect(page.getByLabel("Название", { exact: true })).toHaveValue("Новый профиль");
  mode = "stopped"; await refresh(page); await expect(miner(page).getByRole("button", { name: "Запустить", exact: true })).toBeEnabled();
  await expect(update).toBeEnabled(); await expect(note).toBeHidden(); await expect(note).toHaveText("");
  mode = "changed"; await refresh(page); await expect(page.getByRole("link", { name: "Перезагрузить профили" })).toBeVisible();
  await expect(update).toBeDisabled(); await expect(update).toHaveAccessibleDescription("Настройки профилей изменились. Перезагрузите страницу.");
  await expect(miner(page).getByRole("button", { name: "Запустить", exact: true })).toBeDisabled();
  await expect(page.getByLabel("Название", { exact: true })).toHaveValue("Новый профиль");
});

test("mining explains a disabled update and clears the reason when it can proceed", async ({ page }, info) => {
  await open(page, "mining", "?scenario=paused");
  const row = miner(page);
  await row.locator("summary").click();
  const update = row.getByRole("button", { name: "Обновить майнер", exact: true });
  const reason = row.locator("[data-miner-update-reason]");
  await expect(update).toBeDisabled();
  await expect(reason).toBeVisible();
  await expect(reason).toContainText("Генерация");
  await expect(update).toHaveAttribute("aria-describedby", await reason.getAttribute("id"));
  await row.locator(".resource-update-form").screenshot({ path: info.outputPath("miner-update-blocked.png") });
  await page.route("**/admin/resources/overview**", async route => {
    const response = await route.fetch();
    const value = await response.json();
    value.profiles[1].update = true;
    value.profiles[1].update_reason = "";
    await route.fulfill({ json: value });
  });
  await refresh(page);
  await expect(update).toBeEnabled();
  await expect(reason).toBeHidden();
});

test("resources paused, stale, unavailable and empty sources remain distinct", async ({ page }) => {
  test.setTimeout(60000);
  for (const scenario of ["paused", "stale", "offline", "empty"]) {
    await open(page, "mining", "?scenario=" + scenario);
    if (scenario === "paused") { await expect(page.locator(".resource-state")).toContainText("Пауза для задач"); await expect(page.locator(".resource-pause")).toContainText("Генерация"); }
    if (scenario === "stale") await expect(page.locator(".resource-observation")).toContainText("Наблюдение устарело");
    if (scenario === "offline") await expect(page.locator(".resource-state")).toContainText("Состояние не подтверждено");
    if (scenario === "empty") await expect(page.getByText("Профили майнинга ещё не добавлены.")).toBeVisible();
    else await expect(miner(page).getByRole("button", { name: "Запустить", exact: true })).toBeDisabled();
    await assertNoViewportOverflow(page, scenario);
  }
  await open(page, "service", "?scenario=empty"); await expect(page.getByText("Запросов за этот период нет.")).toBeVisible();
  await page.getByRole("navigation", { name: "Сервисы", exact: true }).getByRole("link", { name: "Майнинг" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Майнинг");
});

test("resources access loss clears private forms and pending confirmation", async ({ page }) => {
  await open(page); let release, waiting = false;
  await page.route("**/admin/resources/overview**", async route => { waiting = true; await new Promise(r => { release = r; }); await route.fulfill({ status: 403, body: "denied" }); });
  await page.getByRole("link", { name: "Обновить состояние" }).click(); await expect.poll(() => waiting).toBe(true);
  await miner(page).getByRole("button", { name: "Остановить", exact: true }).click(); await expect(page.getByRole("dialog")).toBeVisible();
  release(); await expect(page.locator("[data-resource-page]")).toHaveAttribute("data-resource-state", "access");
  await expect(page.getByRole("dialog")).toBeHidden(); await expect(page.getByRole("link", { name: "Войти", exact: true })).toBeFocused();
  expect(await page.locator("[data-resource-private]").textContent()).toBe("");
  expect(await page.locator(".confirm-dialog").textContent()).not.toContain("SRBMiner");
});

test("resources native forms and links remain usable without JavaScript", async ({ browser }) => {
  const context = await browser.newContext({ javaScriptEnabled: false }); const page = await context.newPage();
  try {
    await page.goto((process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080") + "/preview/mining?scenario=stopped");
    await expect(miner(page).getByRole("button", { name: "Запустить", exact: true })).toBeEnabled();
    await miner(page).getByRole("button", { name: "Запустить", exact: true }).click();
    await expect(page.getByRole("status").filter({ hasText: "Майнинг запущен" })).toBeVisible();
    await page.getByRole("navigation", { name: "Сервисы", exact: true }).getByRole("link", { name: "ComfyUI" }).click();
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("ComfyUI");
  } finally { await context.close(); }
});

test("resources long names, open forms and script paths fit narrow widths", async ({ page }, info) => {
  test.setTimeout(60000); await open(page, "mining", "?scenario=long");
  await miner(page, 2).locator("summary").click();
  for (const width of [320, 640, 1280]) { await page.setViewportSize({ width, height: 900 }); await assertNoViewportOverflow(page, "resources " + width); }
  await page.screenshot({ path: info.outputPath("resources-details.png"), fullPage: true });
});
