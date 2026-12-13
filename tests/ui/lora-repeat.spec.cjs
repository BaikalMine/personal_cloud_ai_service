const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");
const source = "task-training-completed", child = "repeat-training-child-001";
const api = "/api/lora-training/repeats";
const quote = () => ({ source_id: source, source_name: "Коллекция керамики", snapshot: { id: "recorded-snapshot-001", name: "Исходный набор керамики", revision: 17 },
  parameters: { resolution: 768, max_steps: 1234, network_dim: 16, network_alpha: 8, learning_rate: 0.00012, seed: 4294967295, sample_count: 19 },
  base_model: "krea2_base_model.safetensors", trigger_word: "ceramicset", recorded_components: true, confirmation: "repeat-fixture-token", expires_at: Math.floor(Date.now() / 1000) + 600 });
const receipt = (deleted = false) => ({ source_id: source, job_id: child, deleted });
const open = async page => {
  await page.goto(`/preview/lora-library?job=${source}`);
  await page.getByRole("button", { name: "Обучить заново", exact: true }).click();
  await expect(page.locator("#lora-repeat-confirm")).toBeVisible();
};

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => { window.EventSource = class extends EventTarget { close() {} }; });
  page.on("pageerror", error => { throw error; });
  await page.route(/\/api\/lora-training\/passports\//, async route => {
    const data = await (await route.fetch()).json();
    data.dataset_snapshot_available = true; data.dataset_snapshot_id = "recorded-snapshot-001";
    await route.fulfill({ json: data });
  });
});

test("exact training confirmation fits themes and only enqueues after explicit launch", async ({ page }, info) => {
  const quotes = [], sends = [];
  await page.route(`**${api}/quote`, route => { quotes.push(new URLSearchParams(route.request().postData())); return route.fulfill({ json: quote() }); });
  await page.route(`**${api}/enqueue`, route => { sends.push(new URLSearchParams(route.request().postData())); return route.fulfill({ status: 201, json: receipt() }); });
  await open(page);
  const dialog = page.locator("#lora-repeat-confirm");
  await expect(dialog).toContainText("4294967295"); await expect(dialog).toContainText("1234"); await expect(dialog).toContainText("16 / 8");
  await expect(dialog.getByRole("link", { name: "Исходный набор" })).toHaveAttribute("href", "/train-lora?version=recorded-snapshot-001");
  expect(quotes).toHaveLength(1); expect(sends).toHaveLength(0);
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme }); await assertNoViewportOverflow(page, `Repeat ${theme}`);
    const bounds = await dialog.locator("footer").boundingBox(); expect(bounds.y + bounds.height).toBeLessThanOrEqual(page.viewportSize().height);
    await page.screenshot({ path: info.outputPath(`lora-repeat-${theme}.png`), animations: "disabled" });
  }
  const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(v => ["serious", "critical"].includes(v.impact)); expect(violations).toEqual([]);
  await dialog.getByRole("button", { name: "Запустить обучение" }).click();
  await expect(dialog.getByRole("link", { name: "Открыть задачу" })).toHaveAttribute("href", /task=lora_training%3Arepeat-training-child-001/);
  expect(sends).toHaveLength(1); expect(sends[0].get("client_request_id")).toBe(quotes[0].get("client_request_id"));
  await page.keyboard.press("Escape");
  await expect(page.getByRole("button", { name: "Обучить заново", exact: true })).toBeFocused();
  await page.reload(); await expect(dialog).not.toBeVisible(); expect(sends).toHaveLength(1);
});

test("grouped card opens run history and continues only after confirmation", async ({ page }) => {
  const runs = [
    { id: "first-training", kind: "lora_training", name: "Коллекция керамики", state: "completed", created_at: "2026-10-30", lora_run_type: "original", lora_version_index: 1 },
    { id: child, kind: "lora_training", name: "Коллекция керамики", state: "cancelled", created_at: "2026-10-31", lora_run_type: "attempt" },
    { id: source, kind: "lora_training", name: "Коллекция керамики", state: "completed", created_at: "2026-11-01", lora_run_type: "repeat", lora_version_index: 2, lora_version_count: 2, lora_run_count: 3 },
  ];
  await page.route(/\/api\/tasks\?/, route => {
    const q = new URL(route.request().url()).searchParams;
    expect(q.has("lora_group") || q.get("group_lora_runs") === "true").toBeTruthy();
    return route.fulfill({ json: { tasks: q.has("lora_group") ? [...runs].reverse() : [runs[2]], total: q.has("lora_group") ? 3 : 1, access: { training: true } } });
  });
  await page.route(`**/api/lora-training/passports/${source}`, route => route.fulfill({ json: {
    job_id: source, family: "krea2", can_continue: true, dataset_snapshot_available: true, dataset_snapshot_id: "recorded-snapshot-001",
  } }));
  const quotes = [], sends = [];
  await page.route(`**${api}/quote`, route => {
    const body = new URLSearchParams(route.request().postData()); quotes.push(body);
    const data = quote(); data.parameters.max_steps = Number(body.get("additional_steps"));
    return route.fulfill({ json: { ...data, initial_adapter: { name: "selected.safetensors" } } });
  });
  await page.route(`**${api}/enqueue`, route => { sends.push(new URLSearchParams(route.request().postData())); return route.fulfill({ json: { ...receipt(), continuation: true } }); });
  await page.goto("/preview/lora-library");
  await expect(page.locator("[data-library-list] [data-library-id]")).toHaveCount(1);
  await expect(page.locator("[data-library-list]")).toContainText("Версий: 2 · Запусков: 3");
  await page.getByRole("button", { name: /Коллекция керамики/ }).click();
  await page.getByText("История запусков", { exact: true }).click();
  await expect(page.getByRole("button", { name: /Отдельный запуск.*Отменено/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /Версия 1 · Исходное обучение/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /Версия 2 · Обучение заново/ })).toBeDisabled();
  await page.getByRole("button", { name: "Дообучить версию" }).click();
  const dialog = page.locator("#lora-repeat-confirm");
  await dialog.getByLabel("Дополнительные шаги").fill("450");
  await dialog.getByRole("button", { name: "Проверить параметры" }).click();
  await expect(dialog).toContainText("selected.safetensors");
  expect(quotes[0].get("source_id")).toBe(source);
  expect(quotes[0].get("additional_steps")).toBe("450");
  expect(sends).toHaveLength(0);
  await assertNoViewportOverflow(page, "LoRA continuation");
  await dialog.getByRole("button", { name: "Запустить обучение" }).click();
  await expect(dialog).toContainText("Дообучение поставлено в очередь");
  expect(sends[0].get("client_request_id")).toBe(quotes[0].get("client_request_id"));
});

test("lost response recovers the same request after reload without enqueue replay", async ({ page }) => {
  let sends = 0, submitted, recovered;
  await page.route(`**${api}/quote`, route => route.fulfill({ json: quote() }));
  await page.route(`**${api}/enqueue`, route => { sends++; submitted = new URLSearchParams(route.request().postData()).get("client_request_id"); return route.abort("failed"); });
  await page.route(/\/api\/lora-training\/repeats\?/, route => { recovered = new URL(route.request().url()).searchParams.get("request"); return route.fulfill({ json: receipt() }); });
  await open(page); await page.locator("[data-repeat-enqueue]").click();
  await expect(page.locator("[data-repeat-message]")).toContainText("не подтверждён");
  await page.reload(); await expect(page.locator("[data-repeat-task]")).toBeVisible();
  expect(sends).toBe(1); expect(recovered).toBe(submitted);
});

test("missing response permits confirmation with the original request and deleted receipt stays final", async ({ page }) => {
  const requests = []; let sends = 0;
  await page.route(`**${api}/quote`, route => { requests.push(new URLSearchParams(route.request().postData()).get("client_request_id")); return route.fulfill({ json: quote() }); });
  await page.route(`**${api}/enqueue`, route => { sends++; return sends === 1 ? route.abort("failed") : route.fulfill({ json: receipt(true) }); });
  await page.route(/\/api\/lora-training\/repeats\?/, route => route.fulfill({ status: 404, json: { error: "missing" } }));
  await open(page); await page.locator("[data-repeat-enqueue]").click(); await page.locator("[data-repeat-recover]").click();
  await expect(page.locator("[data-repeat-message]")).toContainText("пока не найдено");
  await page.locator("[data-repeat-prepare]").click(); await page.locator("[data-repeat-enqueue]").click();
  await expect(page.locator("[data-repeat-message]")).toContainText("Задание удалено");
  await expect(page.locator("[data-repeat-task]")).not.toBeVisible(); expect(requests).toHaveLength(2); expect(requests[1]).toBe(requests[0]);
});

test("blocked persistence refuses the launch and unavailable profile leaves no confirmation", async ({ page }) => {
  let sends = 0, unavailable = false;
  await page.addInitScript(() => { const set = Storage.prototype.setItem; Storage.prototype.setItem = function(key, value) { if (String(key).startsWith("gateway.lora-repeat.pending.")) throw new Error("blocked"); return set.call(this, key, value); }; });
  await page.route(`**${api}/quote`, route => unavailable ? route.fulfill({ status: 409, json: { error: "Профиль обучения недоступен." } }) : route.fulfill({ json: { ...quote(), recorded_components: false } }));
  await page.route(`**${api}/enqueue`, route => { sends++; return route.fulfill({ json: receipt() }); });
  await open(page); await expect(page.locator("[data-repeat-message]")).toContainText("не записаны");
  await page.locator("[data-repeat-enqueue]").click(); await expect(page.locator("[data-repeat-message]")).toContainText("Обучение не отправлено"); expect(sends).toBe(0);
  await page.locator("[data-repeat-close]").click(); unavailable = true;
  await page.getByRole("button", { name: "Обучить заново", exact: true }).click();
  await expect(page.locator("[data-repeat-message]")).toContainText("Профиль обучения недоступен"); await expect(page.locator("[data-repeat-enqueue]")).not.toBeVisible();
});

test("late confirmation cannot replace a reopened dialog and access loss clears facts", async ({ page }) => {
  let release, count = 0;
  const held = new Promise(resolve => { release = resolve; });
  await page.route(`**${api}/quote`, async route => { count++; if (count === 1) { await held; return route.fulfill({ json: quote() }); } return route.fulfill({ status: 403, json: { error: "Доступ закрыт." } }); });
  await open(page); await expect.poll(() => count).toBe(1); await page.locator("[data-repeat-close]").click();
  await page.getByRole("button", { name: "Обучить заново", exact: true }).click();
  await expect(page.locator("[data-repeat-message]")).toContainText("Доступ к обучению закрыт"); release();
  await expect(page.locator("[data-repeat-facts]")).toBeEmpty(); await expect(page.locator("[data-repeat-enqueue]")).not.toBeVisible();
});

test("320px keeps the confirmation action and its full label inside the viewport", async ({ page }, info) => {
  await page.setViewportSize({ width: 320, height: 568 });
  await page.route(`**${api}/quote`, route => route.fulfill({ json: quote() }));
  await open(page); await expect(page.locator("[data-repeat-enqueue]")).toBeVisible();
  const bounds = await page.locator("[data-repeat-enqueue]").boundingBox(); expect(bounds.x).toBeGreaterThanOrEqual(0); expect(bounds.x + bounds.width).toBeLessThanOrEqual(320); expect(bounds.y + bounds.height).toBeLessThanOrEqual(568);
  await assertNoViewportOverflow(page, "320px exact repeat");
  for (const theme of ["dark", "light"]) { await page.emulateMedia({ colorScheme: theme }); await page.screenshot({ path: info.outputPath(`repeat-320-${theme}.png`), animations: "disabled" }); }
});

test("a repeated LoRA retains the source identity after the source is deleted", async ({ page }) => {
  let available = true;
  await page.route(/\/api\/lora-training\/passports\//, async route => {
    const data = await (await route.fetch()).json();
    data.repeat_source = { id: "original-training-0001", name: "Исходная коллекция", available };
    await route.fulfill({ json: data });
  });
  await page.goto(`/preview/lora-library?job=${source}`);
  await expect(page.locator("[data-library-body]")).toContainText("Исходная коллекция");
  await expect(page.getByRole("link", { name: "Исходное обучение", exact: true })).toHaveAttribute("href", "/train-lora?job=original-training-0001");
  available = false; await page.reload();
  await expect(page.locator("[data-library-body]")).toContainText("Исходное обучение удалено");
  await expect(page.getByRole("link", { name: "Исходное обучение", exact: true })).not.toBeVisible();
});
