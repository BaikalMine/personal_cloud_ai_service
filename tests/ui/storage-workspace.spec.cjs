const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow, settlePage } = require("./helpers.cjs");
const dialog = page => page.locator("[data-storage-operation]");
const first = "portrait_soft-window-light_0042.png";
const pointer = page => page.evaluate(() => {
  const key = `ai-gateway.storage-operation.${document.querySelector('[data-storage-page]').dataset.owner}`;
  return JSON.parse(localStorage.getItem(key));
});
async function start(page, filename = first) {
  await page.getByRole("checkbox", { name: `Выбрать ${filename}`, exact: true }).check();
  await page.getByRole("button", { name: "Проверить очистку", exact: true }).click();
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toBeVisible();
}
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => { window.EventSource = class extends EventTarget { close() {} }; });
  page.on("pageerror", error => { throw error; });
});

test("storage categories, filters, paging and protected observations", async ({ page }, info) => {
  await page.goto("/preview/storage");
  await expect(page.locator("[data-storage-count]")).toHaveText("1–50 из 67");
  await settlePage(page);
  expect(await page.locator("[data-storage-list]").evaluate(list => {
    const bounds = list.getBoundingClientRect();
    return [...list.querySelectorAll(".storage-row-action button")].filter(button => {
      const rect = button.getBoundingClientRect();
      return rect.x < bounds.x - 1 || rect.right > bounds.right + 1 || rect.width < 44 || rect.height < 44;
    }).map(button => button.getAttribute("aria-label"));
  })).toEqual([]);
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await assertNoViewportOverflow(page, `storage registry ${theme}`);
    await page.screenshot({ path: info.outputPath(`registry-${theme}.png`) });
  }
  await page.getByRole("button", { name: "Следующая страница", exact: true }).click();
  await expect(page.locator("[data-storage-count]")).toHaveText("51–67 из 67");
  await page.getByRole("button", { name: "Предыдущая страница", exact: true }).click();
  await expect(page.locator("[data-storage-count]")).toHaveText("1–50 из 67");
  await page.getByRole("searchbox", { name: "Поиск", exact: true }).fill("does-not-exist");
  await page.getByRole("button", { name: "Найти", exact: true }).click();
  await expect(page.locator("[data-storage-list]")).toContainText("Подходящих объектов нет");
  await page.getByRole("searchbox", { name: "Поиск", exact: true }).fill("");
  await page.getByRole("button", { name: "Файлы на диске", exact: true }).click();
  await expect(page.locator("[data-storage-list]")).toContainText("Не учтён в реестре");
  await expect(page.locator("[data-storage-list] input[type=checkbox]")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("files.png") });
  await page.getByRole("tab", { name: "Обучение", exact: true }).click();
  await expect(page.getByRole("checkbox", { name: "Выбрать krea2Raw_v10.safetensors", exact: true })).toBeDisabled();
  await expect(page.locator("[data-storage-metrics]")).toContainText("На этой странице");
  await assertNoViewportOverflow(page, "training objects");
  await page.screenshot({ path: info.outputPath("training.png") });
  await page.getByRole("tab", { name: "База данных", exact: true }).click();
  await expect(page.locator("[data-storage-database-panel]")).toBeVisible();
  await assertNoViewportOverflow(page, "database");
  await page.getByRole("tab", { name: "ComfyUI", exact: true }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("tab", { name: "Обучение", exact: true })).toHaveAttribute("aria-selected", "true");
  const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(v => ["serious", "critical"].includes(v.impact));
  expect(violations).toEqual([]);
});

test("exact cleanup persists, confirms once and restores focus", async ({ page }, info) => {
  const sends = [];
  page.on("request", r => { if (r.method() === "POST" && /\/operations/.test(r.url())) sends.push(r); });
  await page.goto("/preview/storage"); await start(page);
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toBeEnabled();
  expect(sends).toHaveLength(1); const saved = await pointer(page);
  expect(saved.phase).toBe("prepare"); expect(saved.selection[0].key).toBe("cleanup:1");
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await assertNoViewportOverflow(page, `cleanup confirmation ${theme}`);
    await page.screenshot({ path: info.outputPath(`confirmation-${theme}.png`) });
  }
  if (info.project.name === "mobile-390") {
    await page.setViewportSize({ width: 320, height: 800 });
    await assertNoViewportOverflow(page, "320px confirmation");
    await page.screenshot({ path: info.outputPath("confirmation-320.png") });
  }
  await page.keyboard.press("Escape"); await expect(dialog(page)).not.toBeVisible();
  await expect(page.getByRole("button", { name: "Вернуться к операции" })).toBeFocused();
  await page.getByRole("button", { name: "Вернуться к операции" }).click();
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toBeEnabled();
  await dialog(page).getByRole("button", { name: "Удалить выбранное" }).click();
  await expect(dialog(page).locator("[data-storage-operation-message]")).toContainText("Завершено");
  await expect.poll(() => pointer(page)).toBeNull();
  expect(sends).toHaveLength(2);
  expect(new URL(sends[1].url()).pathname.endsWith(`/${saved.id}/confirm`)).toBe(true);
  expect(sends[1].postDataJSON()).toEqual({ request_hash: "a".repeat(64), confirm: true });
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Операции", exact: true }).click();
  await page.getByRole("button", { name: /^Открыть операцию:/ }).first().click();
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toHaveCount(0);
  expect(sends).toHaveLength(2);
});

test("mismatched inspection cannot confirm even through synthetic click", async ({ page }) => {
  let confirmed = 0;
  page.on("request", r => { if (r.url().endsWith("/confirm")) confirmed++; });
  await page.goto("/preview/storage"); await start(page, "minimax_first-last-frame_studio-study_1080p.mp4");
  const confirm = dialog(page).getByRole("button", { name: "Удалить выбранное" });
  await expect(confirm).toBeDisabled();
  await confirm.dispatchEvent("click"); expect(confirmed).toBe(0);
  await expect(dialog(page)).toContainText("Содержимое изменилось");
  await dialog(page).getByRole("button", { name: "Отменить очистку" }).click();
  await expect.poll(() => pointer(page)).toBeNull();
  await expect(dialog(page).locator("[data-storage-operation-message]")).toContainText("Отменено");
});

test("lost confirmation survives reload and recovers without another delete", async ({ page }) => {
  let sends = 0;
  await page.route("**/operations/*/confirm", async route => { sends++; await route.fetch(); await route.abort("failed"); });
  await page.goto("/preview/storage"); await start(page);
  await dialog(page).getByRole("button", { name: "Удалить выбранное" }).click();
  await expect(dialog(page)).toContainText("Результат запроса неизвестен");
  const saved = await pointer(page); expect(saved.phase).toBe("confirm");
  await page.reload(); await expect(page.locator("[data-storage-recovery]")).toBeVisible();
  await page.getByRole("button", { name: "Вернуться к операции" }).click();
  await expect(dialog(page).locator("[data-storage-operation-message]")).toContainText("Завершено");
  await expect.poll(() => pointer(page)).toBeNull(); expect(sends).toBe(1);
});

test("unknown confirmation 404 keeps pointer and never offers forget or resend", async ({ page }) => {
  await page.route("**/operations/*/confirm", route => route.abort("failed"));
  await page.goto("/preview/storage"); await start(page);
  await dialog(page).getByRole("button", { name: "Удалить выбранное" }).click();
  await expect(dialog(page)).toContainText("Результат запроса неизвестен");
  const saved = await pointer(page);
  await page.route(`**/operations/${saved.id}`, route => route.fulfill({ status: 404, json: { error: "storage_operation_missing" } }));
  await page.reload(); await page.getByRole("button", { name: "Вернуться к операции" }).click();
  await expect(dialog(page)).toContainText("Операция пока не найдена");
  await expect(dialog(page).getByRole("button", { name: "Забыть проверку" })).toHaveCount(0);
  await expect(dialog(page).getByRole("button", { name: "Повторить проверку" })).toHaveCount(0);
  expect(await pointer(page)).toEqual(saved);
});

test("cross-tab changes revoke confirmation and storage failure prevents preparation", async ({ page, context }) => {
  await page.goto("/preview/storage"); await start(page);
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toBeEnabled();
  const other = await context.newPage(); await other.goto("/preview/storage");
  await other.evaluate(() => { const key = Object.keys(localStorage).find(k => k.startsWith("ai-gateway.storage-operation.")); localStorage.removeItem(key); });
  await expect(dialog(page)).toContainText("Операция изменена в другой вкладке");
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toHaveCount(0);
  await other.close(); await page.keyboard.press("Escape"); await page.reload();
  await page.evaluate(() => { Storage.prototype.setItem = () => { throw new Error("denied"); }; });
  await page.getByRole("checkbox", { name: `Выбрать ${first}`, exact: true }).check();
  await page.getByRole("button", { name: "Проверить очистку", exact: true }).click();
  await expect(page.locator("[data-storage-recovery]")).toContainText("Удаление не отправлено");
  await expect(dialog(page)).not.toBeVisible();
});

test("training cleanup protects originals and reports confirmed bytes", async ({ page }) => {
  await page.goto("/preview/storage?view=training");
  await start(page, "portrait-window-light/cache");
  await expect(dialog(page)).toContainText("512 МиБ");
  await dialog(page).getByRole("button", { name: "Удалить выбранное" }).click();
  await expect(dialog(page).locator("[data-storage-operation-message]")).toContainText("Завершено");
  await expect.poll(() => pointer(page)).toBeNull();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("checkbox", { name: "Выбрать portrait-window-light/cache", exact: true })).toBeDisabled();
});

test("offline and access loss clear stale actionable data", async ({ page }) => {
  await page.goto("/preview/storage"); await expect(page.locator("[data-storage-count]")).toContainText("67");
  await page.route(/\/admin\/storage\/comfy\?/, route => route.fulfill({ status: 503, json: { error: "comfy_storage_unavailable" } }));
  await page.getByRole("button", { name: "Обновить данные", exact: true }).click();
  await expect(page.locator("[data-storage-list]")).toContainText("Данные не загружены");
  await expect(page.locator("[data-storage-metrics]")).toBeEmpty();
  await page.unroute(/\/admin\/storage\/comfy\?/);
  await page.getByRole("button", { name: "Обновить данные", exact: true }).click();
  await start(page);
  await page.route("**/operations/*/cancel", route => route.fulfill({ status: 403, json: { error: "access_denied" } }));
  await dialog(page).getByRole("button", { name: "Отменить очистку" }).click();
  await expect(dialog(page)).not.toBeVisible();
  await expect(page.locator("[data-storage-list]")).toBeEmpty();
  await expect(page.locator("[data-storage-status]")).toContainText("Доступ закрыт");
  await expect(page.locator("[data-storage-database-panel]")).toBeEmpty();
  await expect(page.getByRole("button", { name: "Вернуться к операции" })).toBeDisabled();
  expect(await pointer(page)).not.toBeNull();
});

test("a late operation read cannot restore actions revoked by another tab", async ({ page, context }) => {
  await page.goto("/preview/storage"); await start(page);
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toBeEnabled();
  const saved = await pointer(page);
  let release, arrived;
  const held = new Promise(resolve => { release = resolve; }), requested = new Promise(resolve => { arrived = resolve; });
  await page.route(`**/operations/${saved.id}`, async route => { const response = await route.fetch(); arrived(); await held; await route.fulfill({ response }); });
  await dialog(page).getByRole("button", { name: "Обновить состояние" }).click();
  await requested;
  const other = await context.newPage(); await other.goto("/preview/storage");
  await other.evaluate(() => { const key = Object.keys(localStorage).find(k => k.startsWith("ai-gateway.storage-operation.")); localStorage.removeItem(key); });
  await expect(page.locator("[data-storage-recovery]")).not.toBeVisible();
  release(); await other.close();
  await expect(dialog(page).getByRole("button", { name: "Обновить состояние" })).toBeEnabled();
  const confirm = dialog(page).getByRole("button", { name: "Удалить выбранное" });
  await expect(confirm).toBeDisabled();
  await confirm.dispatchEvent("click");
  expect(await pointer(page)).toBeNull();
});

test("lost preparation reuses its exact ID, expired preview cancels without deletion", async ({ page }) => {
  const ids = [];
  await page.route("**/admin/storage/comfy/operations", async route => {
    if (route.request().method() !== "POST") return route.continue();
    ids.push(route.request().postDataJSON().id);
    if (ids.length === 1) return route.abort("failed");
    const response = await route.fetch(), data = await response.json();
    data.operation.expires_at = new Date(Date.now() - 60000).toISOString();
    await route.fulfill({ response, json: data });
  });
  await page.goto("/preview/storage");
  await page.getByRole("checkbox", { name: `Выбрать ${first}`, exact: true }).check();
  await page.getByRole("button", { name: "Проверить очистку", exact: true }).click();
  await expect(dialog(page)).toContainText("Номер проверки сохранён");
  const saved = await pointer(page);
  await dialog(page).getByRole("button", { name: "Проверить состояние", exact: true }).click();
  await expect(dialog(page)).toContainText("Операция пока не найдена");
  await dialog(page).getByRole("button", { name: "Повторить проверку" }).click();
  await expect(dialog(page)).toContainText("Срок истёк");
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toHaveCount(0);
  expect(ids).toEqual([saved.id, saved.id]);
  await dialog(page).getByRole("button", { name: "Отменить очистку" }).click();
  await expect.poll(() => pointer(page)).toBeNull();
});

test("active operation reconciles same ID without a repeated confirmation", async ({ page }) => {
  let confirms = 0, reconciles = 0;
  await page.route("**/operations/*/confirm", async route => {
    confirms++; const response = await route.fetch(), data = await response.json();
    data.operation.state = "unconfirmed"; data.can_confirm = false; data.can_reconcile = true;
    await route.fulfill({ status: 202, json: data });
  });
  await page.route("**/operations/*/reconcile", async route => { reconciles++; return route.continue(); });
  await page.goto("/preview/storage"); await start(page);
  await dialog(page).getByRole("button", { name: "Удалить выбранное" }).click();
  await expect(dialog(page)).toContainText("Итог ожидает подтверждения хоста");
  expect(await pointer(page)).not.toBeNull();
  await dialog(page).getByRole("button", { name: "Проверить на хосте" }).click();
  await expect(dialog(page).locator("[data-storage-operation-message]")).toContainText("Завершено");
  await expect.poll(() => pointer(page)).toBeNull(); expect(confirms).toBe(1); expect(reconciles).toBe(1);
});

test("missing file confirms zero released bytes", async ({ page }) => {
  await page.goto("/preview/storage"); await start(page, "already-missing-on-host.png");
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toBeEnabled();
  await expect(dialog(page)).toContainText("Файл отсутствует");
  await dialog(page).getByRole("button", { name: "Удалить выбранное" }).click();
  await expect(dialog(page).locator("[data-storage-operation-message]")).toContainText("Завершено");
  await expect(dialog(page).locator(".storage-operation-files")).toContainText("Подтверждено: 0 Б");
});

test("unreadable roots, partial scans and changed cursors remain explicit", async ({ page }, info) => {
  let issue = "scan_limit";
  await page.route(/\/admin\/storage\/comfy\/files\?/, async route => {
    if (new URL(route.request().url()).searchParams.has("cursor")) return route.fulfill({ status: 409, json: { error: "inventory_changed" } });
    const response = await route.fetch(), data = await response.json();
    data.inventory.complete = false; data.inventory.issue = issue;
    if (issue.startsWith("root")) Object.assign(data.inventory, { items: [], matched_items: 0, total_files: 0, logical_bytes: 0, next_cursor: "" });
    else data.inventory.next_cursor = "c".repeat(64);
    return route.fulfill({ response, json: data });
  });
  await page.goto("/preview/storage?mode=files&kind=output");
  await expect(page.locator("[data-storage-notice]")).toContainText("Достигнут предел обхода");
  await page.screenshot({ path: info.outputPath("partial-files.png") });
  await page.getByRole("button", { name: "Следующая страница", exact: true }).click();
  await expect(page.locator("[data-storage-status]")).toContainText("Список файлов изменился");
  issue = "root_unavailable";
  await page.getByRole("button", { name: "Обновить данные", exact: true }).click();
  await expect(page.locator("[data-storage-notice]")).toContainText("Каталог недоступен");
  await expect(page.locator("[data-storage-metrics] > div").first()).toContainText("Нет данных");
  await expect(page.locator("[data-storage-metrics] > div").first()).not.toContainText("0 Б");
});

test("read-only mode and malformed inspection never offer executable cleanup", async ({ page }) => {
  await page.route(/\/admin\/storage\/comfy\?/, async route => {
    const response = await route.fetch(), data = await response.json();
    data.manual_cleanup_available = false; data.manual_cleanup_reason = "restore_drill";
    return route.fulfill({ response, json: data });
  });
  await page.goto("/preview/storage");
  await page.getByRole("checkbox", { name: `Выбрать ${first}`, exact: true }).check();
  await expect(page.getByRole("button", { name: "Проверить очистку", exact: true })).toBeDisabled();
  await expect(page.locator("[data-storage-notice]")).toContainText("только чтение");
  await page.unroute(/\/admin\/storage\/comfy\?/);
  await page.getByRole("button", { name: "Обновить данные", exact: true }).click();
  await page.route("**/admin/storage/comfy/inspect", route => route.fulfill({ json: { inspection: { complete: true, items: [{ key: "cleanup:2", version: "a".repeat(64), status: "matched" }] } } }));
  await start(page);
  await expect(dialog(page)).toContainText("Ответ хоста не прошёл проверку");
  await expect(dialog(page).getByRole("button", { name: "Удалить выбранное" })).toBeDisabled();
});

test("database survives no JavaScript and confirmation fits enlarged layout", async ({ page, browser, baseURL }, info) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: { width: 390, height: 844 } });
  const native = await context.newPage(); await native.goto(`${baseURL}/preview/storage`);
  await expect(native.locator("[data-storage-database-panel]")).toBeVisible();
  await expect(native.locator("[data-storage-tabs]")).not.toBeVisible();
  await assertNoViewportOverflow(native, "no JavaScript database");
  await context.close();
  await page.setViewportSize({ width: 640, height: 450 });
  await page.goto("/preview/storage"); await start(page);
  await assertNoViewportOverflow(page, "200 percent equivalent layout");
  const controls = dialog(page).locator("footer button");
  for (const control of await controls.all()) {
    const rect = await control.boundingBox();
    expect(rect.y).toBeGreaterThanOrEqual(0); expect(rect.y + rect.height).toBeLessThanOrEqual(451);
  }
  await page.screenshot({ path: info.outputPath("confirmation-zoom.png") });
  const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(v => ["serious", "critical"].includes(v.impact));
  expect(violations).toEqual([]);
  await page.keyboard.press("Tab");
  expect(await dialog(page).evaluate(node => node.contains(document.activeElement))).toBe(true);
});
