const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");
const completed = '[data-library-id="task-training-completed"]';
const running = '[data-library-id="task-training-running"]';
const listAPI = /\/api\/tasks(?:\?|$)/;
const passportAPI = /\/api\/lora-training\/passports\//;

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => { window.EventSource = class extends EventTarget { close() {} }; });
});

test("library, passport and full hashes fit both themes without starting work", async ({ page }, info) => {
  const writes = [], details = [];
  page.on("request", request => {
    if (request.method() === "POST") writes.push(request.url());
    if (new URL(request.url()).pathname.startsWith("/api/lora-training/passports/")) details.push(request.url());
  });
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.goto("/preview/lora-library");
    await expect(page.locator(completed)).toBeVisible();
    await expect(page.locator(completed)).toContainText("Готово");
    await expect(page.locator(`${completed} img`)).toHaveAttribute("alt", "Кадр исходного набора обучения");
    await expect.poll(() => page.locator(`${completed} img`).evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
    if (theme === "light") expect(details).toEqual([]);
    await assertNoViewportOverflow(page, "LoRA library");
    await page.screenshot({ path: info.outputPath(`lora-library-${theme}.png`) });
    await page.locator(completed).click();
    await expect(page.locator("#lora-library-title")).toHaveText("Коллекция керамики");
    await expect(page.locator(".lora-trigger dd")).toHaveText("ceramicset");
    await page.getByText("Паспорт обучения", { exact: true }).click();
    await expect(page.locator("[data-library-body]")).toContainText("9223372036854775806");
    await expect(page.locator("[data-library-body]")).toContainText("Фактическое исполнение");
    await expect(page.locator("[data-library-actions]").getByRole("link", { name: "Задача", exact: true })).toHaveAttribute("href", /task=lora_training%3Atask-training-completed/);
    await assertNoViewportOverflow(page, "LoRA passport");
    const actionBounds = await page.locator("[data-library-actions]").boundingBox();
    expect(actionBounds.y + actionBounds.height).toBeLessThanOrEqual(page.viewportSize().height + 1);
    await page.screenshot({ path: info.outputPath(`lora-passport-${theme}.png`) });
    const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
    expect(violations).toEqual([]);
    await page.locator("[data-library-close]").click();
    await expect(page.locator(completed)).toBeFocused();
  }
  expect(writes).toEqual([]);
});

test("search, selection and exact recorded source survive reload", async ({ page }) => {
  await page.route(passportAPI, async route => {
    const data = await (await route.fetch()).json();
    data.dataset_snapshot_available = true; data.dataset_snapshot_id = "recorded-version-17";
    await route.fulfill({ json: data });
  });
  await page.route("**/api/tasks/detail?**", async route => {
    const data = await (await route.fetch()).json();
    data.training.can_download = true; data.training.download_url = `/train-lora/${data.id}/download`;
    await route.fulfill({ json: data });
  });
  await page.goto("/train-lora");
  await page.getByRole("searchbox").fill("керамики");
  await expect(page.locator(completed)).toBeVisible();
  await expect(page.locator(running)).toHaveCount(0);
  await page.locator(completed).click();
  await expect(page.getByRole("link", { name: "Исходный набор" })).toHaveAttribute("href", "/train-lora?version=recorded-version-17");
  await expect(page.getByRole("link", { name: "Скачать LoRA" })).toHaveAttribute("href", "/train-lora/task-training-completed/download");
  await page.reload();
  await expect(page.locator("#lora-library-title")).toHaveText("Коллекция керамики");
  await expect(page.getByRole("searchbox")).toHaveValue("керамики");
  await page.locator("[data-library-close]").click();
  await expect(page).not.toHaveURL(/job=/);
});

test("legacy and unavailable source do not invent execution or a newer dataset", async ({ page }) => {
  await page.route(passportAPI, async route => {
    const data = await (await route.fetch()).json(); delete data.execution;
    data.evidence_state = "not_recorded"; data.dataset_snapshot_available = false;
    data.dataset_snapshot_id = "expired-source";
    await route.fulfill({ json: data });
  });
  await page.goto("/preview/lora-library?job=task-training-completed");
  await expect(page.locator("[data-library-body]")).toContainText("данные об исполнении не записаны");
  await expect(page.getByRole("link", { name: "Исходный набор" })).toHaveCount(0);
  await page.getByText("Паспорт обучения", { exact: true }).click();
  await expect(page.locator("[data-library-body]")).not.toContainText("Фактическое исполнение");
});

test("late passport cannot replace a different selection", async ({ page }) => {
  let release;
  const held = new Promise(resolve => { release = resolve; });
  let waiting = false;
  await page.route(passportAPI, async route => {
    const response = await route.fetch();
    if (route.request().url().endsWith("task-training-running")) { waiting = true; await held; }
    await route.fulfill({ response }).catch(() => {});
  });
  await page.goto("/preview/lora-library");
  await page.locator(running).click();
  await expect.poll(() => waiting).toBe(true);
  await page.locator("[data-library-close]").click();
  await page.locator(completed).click();
  await expect(page.locator("#lora-library-title")).toHaveText("Коллекция керамики");
  release();
  await expect(page.locator("#lora-library-title")).toHaveText("Коллекция керамики");
});

test("read failure has retry, revoked access clears rows and passport", async ({ page }) => {
  let status = 503;
  await page.route(passportAPI, async route => status ? route.fulfill({ status, json: { error: "unavailable" } }) : route.continue());
  await page.goto("/preview/lora-library?job=task-training-completed");
  await expect(page.locator("[data-library-body]")).toContainText("Проверьте соединение");
  status = 0;
  await page.getByRole("button", { name: "Повторить", exact: true }).click();
  await expect(page.locator("#lora-library-title")).toHaveText("Коллекция керамики");
  await page.locator("[data-library-close]").click();
  status = 403;
  await page.locator(completed).click();
  await expect(page.locator("[data-library-inspector]")).not.toBeVisible();
  await expect(page.locator("[data-library-list] [data-library-id]")).toHaveCount(0);
  await expect(page.locator("[data-library-error]")).toHaveText("Доступ к обучению закрыт.");
});

test("revision change reconciles pagination without duplicate or stale rows", async ({ page }) => {
  let changed = false;
  await page.route(listAPI, async route => {
    const url = new URL(route.request().url());
    const row = id => ({ id, kind: "lora_training", name: id, state: "completed", created_at: "2026-09-07T00:00:00Z" });
    await route.fulfill({ json: { tasks: url.searchParams.has("cursor") ? [row("second")] : [row(changed ? "replacement" : "first")], total: changed ? 1 : 2, revision: changed ? 2 : 1, next_cursor: changed ? "" : "next", access: { training: true } } });
  });
  await page.goto("/preview/lora-library");
  await expect(page.locator('[data-library-id="first"]')).toBeVisible();
  changed = true;
  await page.getByRole("button", { name: "Показать ещё" }).click();
  await expect(page.locator('[data-library-id="replacement"]')).toBeVisible();
  await expect(page.locator("[data-library-id]")).toHaveCount(1);
  await expect(page.getByRole("button", { name: "Показать ещё" })).not.toBeVisible();
});

test("datasets open exact saved set and new training opens existing editor", async ({ page }) => {
  const unwanted = [];
  page.on("request", request => {
    const path = new URL(request.url()).pathname;
    if (path === "/api/lora-datasets/saved-set-9" || request.method() === "POST") unwanted.push(path);
  });
  await page.route("**/api/lora-datasets", route => route.fulfill({ json: { datasets: [{ id: "saved-set-9", name: "Предметная съёмка", image_count: 24, size_bytes: 52428800, updated_at: "2026-09-07T00:00:00Z", expires_at: "2026-10-07T00:00:00Z" }] } }));
  await page.goto("/preview/lora-library");
  await page.getByText("Наборы", { exact: true }).click();
  await expect(page.locator('[data-library-id="saved-set-9"]')).toHaveAttribute("href", "/train-lora?dataset=saved-set-9");
  await expect(page.locator("[data-library-state-field]")).not.toBeVisible();
  await page.getByRole("searchbox").fill("отсутствует");
  await expect(page.locator("[data-library-list]")).toContainText("Ничего не найдено");
  await page.getByRole("link", { name: "Новое обучение" }).click();
  await expect(page).toHaveURL(url => url.pathname === '/train-lora' && url.searchParams.get('new') === '1' && (!url.searchParams.has('stage') || url.searchParams.get('stage') === 'material') && !url.searchParams.has('dataset'));
  await expect(page.locator("[data-lora-library]")).toHaveCount(0);
  await expect(page.locator("form[data-lora-training-form]")).toBeVisible();
  await expect(page.locator("[data-dataset-status]")).toHaveText("Новый набор");
  expect(unwanted).toEqual([]);
});

test("320px long names and passport remain readable; Escape restores selection", async ({ page }, info) => {
  await page.setViewportSize({ width: 320, height: 740 });
  await page.route("**/api/tasks/detail?**", async route => {
    const data = await (await route.fetch()).json(); data.training.name = "ОченьДлинноеНазваниеБезПробеловДляОбученнойLoRA".repeat(2);
    await route.fulfill({ json: data });
  });
  await page.goto("/preview/lora-library");
  await page.locator(completed).click();
  await expect(page.locator("#lora-library-title")).toContainText("ОченьДлинное");
  await page.getByText("Паспорт обучения", { exact: true }).click();
  await assertNoViewportOverflow(page, "320px LoRA passport");
  const overflow = await page.locator("[data-library-inspector]").evaluate(el => el.scrollWidth > el.clientWidth + 1);
  expect(overflow).toBe(false);
  await page.screenshot({ path: info.outputPath("lora-passport-320.png") });
  await page.keyboard.press("Escape");
  await expect(page.locator("[data-library-inspector]")).not.toBeVisible();
  await expect(page.locator(completed)).toBeFocused();
});

test("hidden, expired and external previews never request image bytes", async ({ page }) => {
  const forbidden = [];
  page.on("request", request => { if (request.url().includes("forbidden-preview")) forbidden.push(request.url()); });
  await page.route(listAPI, async route => {
    const data = await (await route.fetch()).json();
    data.tasks[0].preview = { url: "/api/tasks/thumbnail?forbidden-preview=hidden", sensitive: true, expires_unix: Date.now() + 60000 };
    data.tasks[1].preview = { url: "/api/tasks/thumbnail?forbidden-preview=expired", sensitive: false, expires_unix: Date.now() - 1 };
    data.tasks.push({ ...data.tasks[0], id: "external-preview", preview: { url: "https://example.invalid/forbidden-preview", sensitive: false, expires_unix: Date.now() + 60000 } });
    await route.fulfill({ json: data });
  });
  await page.goto("/preview/lora-library");
  await expect(page.locator("[data-library-id]")).toHaveCount(3);
  await expect(page.locator("[data-library-list] img")).toHaveCount(0);
  expect(forbidden).toEqual([]);
});

test("expiring source thumbnail is removed without losing keyboard focus", async ({ page }) => {
  await page.clock.install();
  await page.route(listAPI, async route => {
    const data = await (await route.fetch()).json();
    data.tasks.forEach(item => { if (item.preview) item.preview.expires_unix = Date.now() + 1000; });
    await route.fulfill({ json: data });
  });
  await page.goto("/preview/lora-library");
  await expect(page.locator(`${completed} img`)).toBeVisible();
  await page.locator(completed).focus();
  await page.clock.fastForward(2000);
  await expect(page.locator("[data-library-list] img")).toHaveCount(0);
  await expect(page.locator(completed)).toBeFocused();
});
