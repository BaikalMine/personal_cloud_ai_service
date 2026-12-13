const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow, openStudioOptions, closeStudioOptions } = require("./helpers.cjs");
const id = "task-training-completed";
const adapter = "Trained/Krea2/preview/ceramic-study.safetensors";
const banner = "#generation-job-source";
const source = { source_kind: "lora_training", source_id: id, values: {
  template_id: "text-to-image", generation_workflow: "photoflow-krea2", model: "krea2:test", positive_prompt: "ceramicset",
  loras_configured: "true", lora_1: adapter, lora_model_strength_1: "1", lora_clip_strength_1: "1",
  lora_2: "", lora_model_strength_2: "0", lora_clip_strength_2: "0", lora_3: "", lora_model_strength_3: "0", lora_clip_strength_3: "0",
} };
const sourceURL = `/preview/generate?lora_job=${id}&lora_model=krea2%3Atest`;
const sourceRoute = "**/api/lora-training/source/**";
const track = page => {
  const requests = [];
  page.on("request", request => { if (request.method() === "POST" && /\/generate\/(run|batches\/run)(\?|$)/.test(new URL(request.url()).pathname)) requests.push(request); });
  return requests;
};
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => { localStorage.clear(); sessionStorage.clear(); window.EventSource = class extends EventTarget { close() {} }; });
  page.on("pageerror", error => { throw error; });
});

test("library checks compatibility and opens an editable exact adapter without launching", async ({ page }, info) => {
  const sent = track(page); let checked = 0;
  page.on("request", request => { if (new URL(request.url()).pathname.includes("/lora-training/usage/")) checked++; });
  await page.goto(`/preview/lora-library?job=${id}`);
  const section = page.locator(".lora-use");
  await expect(section).toBeVisible(); expect(checked).toBe(0);
  await section.getByRole("button", { name: "Проверить совместимость" }).click();
  await expect(page.getByRole("link", { name: "Использовать" })).toBeVisible();
  await expect(section.getByRole("combobox")).toHaveValue("krea2:test");
  await expect(section.locator('option[value="krea2:removed"]')).toHaveJSProperty("disabled", true);
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await section.scrollIntoViewIfNeeded();
    await assertNoViewportOverflow(page, `LoRA compatibility ${theme}`);
    await page.screenshot({ path: info.outputPath(`lora-use-${theme}.png`), animations: "disabled" });
  }
  const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
  expect(violations).toEqual([]);
  await page.getByRole("link", { name: "Использовать" }).click();
  await expect(page.locator(banner)).toHaveAttribute("data-state", "ready");
  await expect(page.locator("#positive-prompt")).toHaveValue("ceramicset");
  await expect(page.locator('[data-lora-slots="krea"] [name="lora_1"]')).toHaveValue(adapter);
  await expect(page.locator('[name="batch_enabled"]')).not.toBeChecked();
  await expect.poll(async () => ((await (await page.request.get("/generate/draft")).json()).draft?.values?.lora_1 || "")).toBe(adapter);
  const draft = (await (await page.request.get("/generate/draft")).json()).draft.values;
  expect(draft.parent_job_id || "").toBe(""); expect(sent).toHaveLength(0);
  expect(new URL(page.url()).searchParams.has("lora_job")).toBe(false);
  await page.locator("#generation-job-source-back").click();
  await expect(page.locator("#lora-library-title")).toContainText("Коллекция керамики");
});

test("late LoRA source requires replacement and resets unrelated prior settings", async ({ page }) => {
  const sent = track(page); let release; const held = new Promise(resolve => { release = resolve; });
  await page.route(sourceRoute, async route => { await held; await route.fulfill({ json: source }); });
  await page.goto(sourceURL);
  await expect(page.locator(banner)).toHaveAttribute("data-state", "loading");
  await page.locator("#positive-prompt").fill("My newer prompt");
  await page.locator("#generation-form").evaluate(form => {
    form.elements.seed.value = "987654";
    form.elements.batch_enabled.checked = true;
    form.requestSubmit();
  });
  release();
  await expect(page.locator(banner)).toHaveAttribute("data-state", "conflict");
  await expect(page.locator("#positive-prompt")).toHaveValue("My newer prompt");
  await page.locator("#generation-job-source-replace").click();
  await expect(page.locator(banner)).toHaveAttribute("data-state", "ready");
  await expect(page.locator('[name="seed"]:enabled')).not.toHaveValue("987654");
  await expect(page.locator('[name="batch_enabled"]')).not.toBeChecked();
  await expect(page.locator('[data-lora-slots="krea"] [name="lora_2"]')).toHaveValue("");
  await expect(page.locator('[data-lora-slots="krea"] [name="lora_model_strength_2"]')).toHaveValue("0");
  await expect(page.locator('[data-lora-slots="krea"] [name="lora_clip_strength_2"]')).toHaveValue("0");
  expect(sent).toHaveLength(0);
});

test("unavailable adapter never clears manual text and keeping it aborts retry", async ({ page }) => {
  const sent = track(page);
  await page.route(sourceRoute, route => route.fulfill({ json: { ...source, values: { ...source.values, lora_1: "Missing/adapter.safetensors" } } }));
  await page.goto(sourceURL);
  await expect(page.locator(banner)).toHaveAttribute("data-state", "error");
  await page.locator("#positive-prompt").fill("Keep this prompt");
  await page.locator("#generation-job-source-retry").click();
  await expect(page.locator(banner)).toHaveAttribute("data-state", "conflict");
  await page.locator("#generation-job-source-replace").click();
  await expect(page.locator(banner)).toHaveAttribute("data-state", "error");
  await expect(page.locator("#positive-prompt")).toHaveValue("Keep this prompt");
  await page.locator("#generation-form").evaluate(form => form.requestSubmit()); expect(sent).toHaveLength(0);
  await page.locator("#generation-job-source-keep").click();
  await expect(page.locator(banner)).toBeHidden();
  await expect(page.locator("#positive-prompt")).toHaveValue("Keep this prompt");
});

test("conflicting or incomplete source URLs cannot silently fall back or perform source reads", async ({ page }) => {
  let reads = 0;
  await page.route(sourceRoute, route => { reads++; return route.fulfill({ json: source }); });
  for (const query of [`lora_job=${id}`, "lora_model=krea2%3Atest", `lora_job=${id}&lora_model=krea2%3Atest&edit_job=other`, `lora_job=${id}&lora_model=krea2%3Atest&media=`, `lora_job=${id}&lora_job=other&lora_model=krea2%3Atest`]) {
    await page.goto(`/preview/generate?${query}`);
    await expect(page.locator(banner)).toHaveAttribute("data-state", "error");
    await expect(page.locator("#generation-draft-bar")).toHaveAttribute("data-state", /^(saved|empty|conflict)$/);
  }
  expect(reads).toBe(0);
});

test("stale compatibility and access loss remove the usable link", async ({ page }) => {
  let denied = false;
  await page.route("**/api/lora-training/usage/**", route => route.fulfill(denied ? { status: 403, json: {} } : { json: { job_id: id, state: "ready", message: "Проверено", expires_at: Date.now() + 1800, models: [{ id: "krea2:test", name: "Krea2", available: true }] } }));
  await page.goto(`/preview/lora-library?job=${id}`);
  const check = page.getByRole("button", { name: "Проверить совместимость" });
  await check.click();
  await expect(page.getByRole("link", { name: "Использовать" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Использовать" })).toBeHidden({ timeout: 5000 });
  await expect(page.locator(".lora-use")).toContainText("Проверка устарела");
  denied = true; await check.click();
  await expect(page.locator("[data-library-inspector]")).not.toHaveAttribute("open", "");
  await expect(page.locator("[data-library-error]")).toContainText("Доступ к обучению закрыт");
});

test("only an explicit launch sends the edited LoRA weight and never a training parent ID", async ({ page }) => {
  const sent = track(page);
  await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.route("**/generate/run", route => route.fulfill({ status: 400, json: { error: "fixture captured the explicit launch" } }));
  await page.goto(sourceURL);
  await expect(page.locator(banner)).toHaveAttribute("data-state", "ready");
  await page.locator("#positive-prompt").fill("ceramicset on a white table");
  await openStudioOptions(page, "lora");
  await page.locator('.krea-lora-row [name="lora_model_strength_1"]').fill("0.65");
  await page.locator('.krea-lora-row [name="lora_clip_strength_1"]').fill("0.75");
  await page.keyboard.press("Escape");
  expect(sent).toHaveLength(0);
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator("#generation-submit").click();
  await expect.poll(() => sent.length).toBe(1);
  const body = new URLSearchParams(sent[0].postData());
  expect(body.get("parent_job_id")).toBeNull();
  expect(body.get("lora_1")).toBe(adapter);
  expect(body.get("lora_model_strength_1")).toBe("0.65");
  expect(body.get("lora_clip_strength_1")).toBe("0.75");
  expect(body.get("positive_prompt")).toBe("ceramicset on a white table");
});

test("320px long model name leaves the primary action inside the inspector", async ({ page }, info) => {
  await page.setViewportSize({ width: 320, height: 740 });
  await page.route("**/api/lora-training/usage/**", route => route.fulfill({ json: { job_id: id, state: "ready", message: "Совместимость подтверждена.", expires_at: Date.now() + 60000, models: [{ id: "krea2:test", name: "Krea2_" + "очень-длинное-название-модели".repeat(6), available: true }] } }));
  await page.goto(`/preview/lora-library?job=${id}`);
  await page.getByRole("button", { name: "Проверить совместимость" }).click();
  const use = page.getByRole("link", { name: "Использовать" });
  await expect(use).toBeVisible();
  const box = await use.boundingBox(); expect(box.x).toBeGreaterThanOrEqual(0); expect(box.y + box.height).toBeLessThanOrEqual(740);
  await assertNoViewportOverflow(page, "320px LoRA long model");
  for (const colorScheme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme });
    await page.screenshot({ path: info.outputPath(`lora-use-320-${colorScheme}.png`), animations: "disabled" });
  }
});
