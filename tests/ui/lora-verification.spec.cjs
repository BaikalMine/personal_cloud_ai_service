const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow, openStudioOptions, closeStudioOptions } = require("./helpers.cjs");
const sourceID = "task-training-completed", batchID = "verification-batch-0001";
const url = `/preview/generate?lora_job=${sourceID}&lora_model=krea2%3Atest&lora_check=1`;
const api = "/api/lora-training/verifications";
const plan = { version: 1, cases: [{ prompt: "ceramicset on a white table", seed: "42" }], weights: ["0.5", "1"] };
const result = () => ({ source_id: sourceID, source_name: "Коллекция керамики", source_available: true, plan,
  members: ["completed", "missing", "failed"].map((state, i) => ({ position: i + 1, case_index: 0, variant_index: i, seed: "42", weight: ["0", "0.5", "1"][i], state, job_id: `verification-child-000${i}` })),
  batch: { batch_id: batchID, mode: "lora_verification", state: "partial", total_count: 3, finished_count: 3, completed_count: 1, missing_count: 1, failed_count: 1, cancellable: false,
    jobs: [{ job_id: "verification-child-0000", state: "completed", media: [{ url: "/preview/studio-result.jpg", media_type: "image", filename: "reference.jpg" }] }, { job_id: "verification-child-0002", state: "failed", message: "Ошибка тестового исполнителя", media: [] }] } });

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    if (!sessionStorage.getItem("verification-test")) { localStorage.clear(); sessionStorage.setItem("verification-test", "1"); }
    window.EventSource = class extends EventTarget { close() {} };
  });
  page.on("pageerror", error => { throw error; });
  await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
});

test("inactive LoRA comparison fields never block ordinary generation validation", async ({ page }) => {
  await page.goto("/preview/generate");
  const seedField = page.locator('[data-verification-cases] input[aria-label="Seed основного промпта"]');
  await expect(page.locator("#lora-verification-setup")).toBeHidden();
  await expect(seedField).toBeDisabled();
  await page.goto(url); await expect(seedField).toBeEnabled();
  await openStudioOptions(page, "lora");
  await seedField.fill("-1");
  expect(await seedField.evaluate(input => input.validity.valid)).toBe(false);
  await page.locator("[data-verification-exit]").click();
  await expect(seedField).toBeDisabled();
  expect(await seedField.evaluate(input => input.willValidate)).toBe(false);
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator("#positive-prompt").fill("Ordinary generation after leaving comparison");
  expect(await page.locator("#generation-form").evaluate(form => form.checkValidity())).toBe(true);
});

test("LoRA verification confirms exact count and preserves missing paired results", async ({ page }, info) => {
  const quotes = [], sends = [], ordinary = [];
  page.on("request", r => { if (r.method() === "POST" && ["/generate/run", "/generate/batches"].includes(new URL(r.url()).pathname)) ordinary.push(r); });
  await page.route(`**${api}/quote`, route => {
    const body = new URLSearchParams(route.request().postData()); quotes.push(body);
    const p = JSON.parse(body.get("lora_verification_plan"));
    return route.fulfill({ json: { source_id: sourceID, source_name: "Коллекция керамики", confirmation: "fixture-confirmation", expires_at: Date.now() + 60000, count: p.cases.length * (p.weights.length + 1), quota: { image: { daily_limit: 20, daily_remaining: 15, total_limit: 100, total_remaining: 75 } }, model: "Krea2 fixture", workflow_adapters: ["lenovo_krea2.safetensors"] } });
  });
  await page.route(`**${api}/enqueue`, route => { sends.push(new URLSearchParams(route.request().postData())); return route.fulfill({ status: 201, json: { batch_id: batchID, created: true } }); });
  await page.route(/\/api\/lora-training\/verifications\?/, route => route.fulfill({ json: result() }));
  await page.goto(url);
  await expect(page.locator("#lora-verification-setup")).toBeVisible();
  await expect(page.locator("#generation-batch-builder")).toBeHidden();
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator("#positive-prompt").fill(plan.cases[0].prompt);
  await expect(page.locator('[data-verification-summary]')).toContainText("3 изображений");
  expect(sends).toHaveLength(0); expect(quotes).toHaveLength(0);
  await page.locator("#generation-submit").click();
  const confirm = page.locator("#lora-verification-confirm");
  await expect(confirm).toBeVisible();
  await page.locator("#positive-prompt").dispatchEvent("change");
  await expect(confirm).toBeVisible();
  await expect(confirm).toContainText("списано 3 генераций");
  expect(quotes).toHaveLength(1); expect(sends).toHaveLength(0);
  expect(JSON.parse(quotes[0].get("lora_verification_plan"))).toEqual(plan);
  await confirm.getByRole("button", { name: "Запустить 3 изображений" }).click();
  const compare = page.locator("#lora-verification-comparison");
  await expect(compare).toBeVisible();
  await expect(compare).toContainText("Без проверяемой LoRA");
  await expect(compare).toContainText("Результат удалён");
  await expect(compare).toContainText("Ошибка тестового исполнителя");
  expect(sends).toHaveLength(1); expect(ordinary).toHaveLength(0);
  expect(sends[0].get("client_request_id")).toBe(quotes[0].get("client_request_id"));
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await assertNoViewportOverflow(page, `LoRA paired comparison ${theme}`);
    await page.screenshot({ path: info.outputPath(`lora-comparison-${theme}.png`), animations: "disabled" });
  }
  if (info.project.name === "mobile-390") {
    await page.setViewportSize({ width: 320, height: 800 });
    for (const theme of ["dark", "light"]) {
      await page.emulateMedia({ colorScheme: theme });
      await assertNoViewportOverflow(page, `320px LoRA comparison ${theme}`);
      await page.screenshot({ path: info.outputPath(`lora-comparison-320-${theme}.png`), animations: "disabled" });
    }
  }
  const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(v => ["serious", "critical"].includes(v.impact));
  expect(violations).toEqual([]);
  await compare.getByRole("button", { name: "Открыть изображение" }).click();
  const full = page.locator("#lora-verification-full-image"); await expect(full).toBeVisible();
  await expect.poll(() => full.locator("img").evaluate(image => image.naturalWidth)).toBeGreaterThan(0);
  await full.getByRole("button", { name: "Масштаб 1:1" }).click();
  await expect(full).toHaveClass(/is-actual-size/);
  await page.keyboard.press("Escape"); await expect(full).not.toBeVisible(); await expect(compare).toBeVisible();
  await compare.getByRole("button", { name: "Открыть изображение" }).click();
  await expect(full.getByRole("button", { name: "Масштаб 1:1" })).toHaveAttribute("aria-pressed", "false");
  await page.keyboard.press("Escape");
  await expect(page.locator("#generation-draft-bar")).toHaveAttribute("data-state", "saved");
  await page.reload(); await expect(compare).toBeVisible(); expect(sends).toHaveLength(1);
});

test("editing during a quote cannot enable stale confirmation", async ({ page }) => {
  let release, count = 0; const held = new Promise(resolve => { release = resolve; });
  await page.route(`**${api}/quote`, async route => { count++; await held; return route.fulfill({ json: { source_id: sourceID, confirmation: "stale", count: 3, expires_at: Date.now() + 60000 } }); });
  await page.goto(url); await expect(page.locator("#lora-verification-setup")).toBeVisible();
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator("#generation-submit").click(); await expect.poll(() => count).toBe(1);
  await page.locator("#positive-prompt").fill("Newer prompt"); release();
  await expect(page.locator('[data-verification-message]')).toContainText("Настройки изменились");
  await expect(page.locator("#lora-verification-confirm")).not.toBeVisible();
});

test("additional cases and weights survive a saved draft without sending jobs", async ({ page }, info) => {
  let writes = 0; page.on("request", r => { if (r.method() === "POST" && new URL(r.url()).pathname.includes("/verifications/")) writes++; });
  await page.goto(url); await expect(page.locator("#lora-verification-setup")).toBeVisible();
  await page.getByRole("button", { name: "Добавить промпт и seed" }).click();
  await page.getByRole("textbox", { name: "Промпт 2", exact: true }).fill("ceramicset outdoors");
  await page.getByRole("spinbutton", { name: "Seed 2", exact: true }).fill("99");
  await page.getByRole("spinbutton", { name: "Вес LoRA 2", exact: true }).fill("1.5");
  await expect.poll(async () => (await (await page.request.get("/generate/draft")).json()).draft?.values?.lora_verification_plan || "").toContain("ceramicset outdoors");
  if (info.project.name === "mobile-390") await page.setViewportSize({ width: 320, height: 800 });
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.locator("#lora-verification-setup").scrollIntoViewIfNeeded();
    await assertNoViewportOverflow(page, `LoRA test setup ${theme}`);
    expect(await page.locator("#generation-submit").evaluate(button => button.scrollWidth <= button.clientWidth)).toBe(true);
    await page.screenshot({ path: info.outputPath(`lora-check-setup-${theme}.png`), animations: "disabled" });
  }
  await page.reload();
  await openStudioOptions(page, "lora");
  await expect(page.locator("#lora-verification-setup")).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Промпт 2", exact: true })).toHaveValue("ceramicset outdoors");
  await expect(page.getByRole("spinbutton", { name: "Вес LoRA 2", exact: true })).toHaveValue("1.5");
  expect(writes).toBe(0);
});

test("lost enqueue response recovers by request ID without replay", async ({ page }) => {
  let sends = 0, requests = [];
  await page.route(`**${api}/quote`, route => route.fulfill({ json: { source_id: sourceID, source_name: "LoRA", confirmation: "fixture", expires_at: Date.now() + 60000, count: 3 } }));
  await page.route(`**${api}/enqueue`, route => { sends++; return route.abort("failed"); });
  await page.route(/\/api\/lora-training\/verifications\?/, route => { const query = new URL(route.request().url()).searchParams; if (query.has("request")) requests.push(query.get("request")); return route.fulfill({ json: result() }); });
  await page.goto(url); await expect(page.locator("#lora-verification-setup")).toBeVisible();
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator("#generation-submit").click();
  await page.locator('[data-verification-enqueue]').click();
  await expect(page.locator("#lora-verification-comparison")).toBeVisible();
  expect(sends).toBe(1); expect(requests).toHaveLength(1);
  await expect(page.locator("#generation-draft-bar")).toHaveAttribute("data-state", "saved");
  await page.reload();
  const comparison = page.locator("#lora-verification-comparison");
  await expect(comparison).toBeVisible();
  expect(sends).toBe(1);
  await comparison.getByRole("button", { name: "Закрыть сравнение" }).click();
  await expect(comparison).toBeHidden();
  await openStudioOptions(page, "lora");
  expect(sends).toBe(1);
});

test("history opens a saved comparison and access loss clears its images", async ({ page }) => {
  let denied = false;
  await page.route(/\/api\/lora-training\/verifications\?/, route => {
    const query = new URL(route.request().url()).searchParams;
    return route.fulfill(denied ? { status: 403, json: { error: "Доступ закрыт" } } : { json: query.has("source") ? { source_id: sourceID, items: [{ batch_id: batchID, created_at: "2026-09-07T12:00:00Z", state: "partial", total_count: 3, completed_count: 1, model: "Krea2" }], next_cursor: "0" } : result() });
  });
  await page.goto(`/preview/generate?lora_history=${sourceID}`);
  await page.getByRole("button", { name: "Открыть сравнение", exact: true }).click();
  const compare = page.locator("#lora-verification-comparison"); await expect(compare.locator("img")).toHaveCount(1);
  denied = true; await compare.getByRole("button", { name: "Обновить сравнение" }).click();
  await expect(compare).toContainText("Доступ закрыт"); await expect(compare.locator("img")).toHaveCount(0);
});

test("expired confirmation cannot submit a verification", async ({ page }) => {
  let sends = 0;
  await page.route(`**${api}/quote`, route => route.fulfill({ json: { source_id: sourceID, confirmation: "expired", expires_at: Date.now() - 1, count: 3 } }));
  await page.route(`**${api}/enqueue`, route => { sends++; return route.fulfill({ json: { batch_id: batchID } }); });
  await page.goto(url);
  await expect(page.locator("#lora-verification-setup")).toBeVisible();
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator("#generation-submit").click();
  await page.locator('[data-verification-enqueue]').click();
  await expect(page.locator("#lora-verification-confirm")).not.toBeVisible();
  await expect(page.locator('[data-verification-message]')).toContainText("Подтверждение устарело");
  expect(sends).toBe(0);
});

test("comparison cancellation uses the saved ordinary batch and keeps results", async ({ page }) => {
  const cancellations = [];
  await page.route(/\/api\/lora-training\/verifications\?/, route => {
    const data = result();
    data.batch.state = cancellations.length ? "partial" : "running";
    data.batch.cancellable = !cancellations.length;
    return route.fulfill({ json: data });
  });
  await page.route("**/generate/batches/cancel", route => {
    cancellations.push(new URLSearchParams(route.request().postData()));
    return route.fulfill({ json: { ok: true } });
  });
  await page.goto(`/preview/generate?lora_comparison=${batchID}`);
  const compare = page.locator("#lora-verification-comparison");
  await expect(compare.locator("img")).toHaveCount(1);
  await compare.getByRole("button", { name: "Отменить оставшиеся" }).click();
  await expect(compare.getByRole("button", { name: "Отменить оставшиеся" })).toBeHidden();
  await expect(compare.locator("img")).toHaveCount(1);
  expect(cancellations).toHaveLength(1);
  expect(cancellations[0].get("batch_id")).toBe(batchID);
  expect(cancellations[0].get("csrf")).toBeTruthy();
});

test("unavailable recovery storage prevents dispatch before any work is sent", async ({ page }) => {
  let sends = 0;
  await page.route(`**${api}/quote`, route => route.fulfill({ json: { source_id: sourceID, confirmation: "fixture", expires_at: Date.now() + 60000, count: 3 } }));
  await page.route(`**${api}/enqueue`, route => { sends++; return route.fulfill({ status: 201, json: { batch_id: batchID } }); });
  await page.route(/\/api\/lora-training\/verifications\?/, route => route.fulfill({ json: result() }));
  await page.goto(url);
  await expect(page.locator("#lora-verification-setup")).toBeVisible();
  await page.evaluate(() => {
    const write = Storage.prototype.setItem;
    window.restoreVerificationStorage = () => { Storage.prototype.setItem = write; };
    Storage.prototype.setItem = function (key, value) {
      if (key.startsWith("gateway.lora-verification.pending.")) throw new DOMException("Storage unavailable", "QuotaExceededError");
      return write.call(this, key, value);
    };
  });
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator("#generation-submit").click();
  await page.locator('[data-verification-enqueue]').click();
  await expect(page.locator('[data-verification-message]')).toContainText("Задания не отправлены");
  await expect(page.locator("#lora-verification-confirm")).not.toBeVisible();
  expect(sends).toBe(0);
  await page.evaluate(() => window.restoreVerificationStorage());
  await page.locator("#generation-submit").click();
  await page.locator('[data-verification-enqueue]').click();
  await expect(page.locator("#lora-verification-comparison")).toBeVisible();
  expect(sends).toBe(1);
});
