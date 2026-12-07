const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");
const endpoint = "**/generate/jobs/retry";
const banner = "#generation-job-source";
const sample = id => ({ parent_job_id: id, requires_inputs: false, values: { template_id: "text-to-image", generation_workflow: "photoflow-krea2", model: "krea2:test", positive_prompt: "Exact saved source prompt", seed: "12345", batch_enabled: "true" } });
const launches = page => {
  const requests = [];
  page.on("request", request => { if (request.method() === "POST" && /\/generate\/(run|batches\/run)(\?|$)/.test(new URL(request.url()).pathname)) requests.push(request); });
  return requests;
};
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => { localStorage.clear(); sessionStorage.clear(); window.EventSource = class extends EventTarget { close() {} }; });
  page.on("pageerror", error => { throw error; });
});

test("task row opens exact saved parameters without launching and retains its return filters", async ({ page }, info) => {
  const sent = launches(page); let reads = 0;
  await page.route(endpoint, route => {
    reads++; const id = new URLSearchParams(route.request().postData()).get("job_id");
    expect(id).toBe("task-image-completed"); return route.fulfill({ json: sample(id) });
  });
  await page.goto("/preview/tasks?kind=generation&state=completed");
  await page.locator('[data-task-row-key="generation:task-image-completed"] [data-task-row-action]').click();
  await expect(page.locator(banner)).toHaveAttribute("data-state", "ready");
  await expect(page.locator("#positive-prompt")).toHaveValue("Exact saved source prompt");
  await expect(page.locator('[name="seed"]:enabled')).toHaveValue("12345");
  await expect(page.locator('[name="batch_enabled"]')).not.toBeChecked();
  expect(reads).toBe(1); expect(sent).toHaveLength(0);
  expect(new URL(page.url()).searchParams.has("edit_job")).toBe(false);
  await assertNoViewportOverflow(page, "saved source editing");
  const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
  expect(violations).toEqual([]);
  await page.screenshot({ path: info.outputPath("saved-source-ready.png") });
  await expect.poll(async () => ((await (await page.request.get("/generate/draft")).json()).draft?.values?.parent_job_id || "")).toBe("task-image-completed");
  await page.locator("#generation-job-source-back").click();
  await expect(page.locator("[data-task-detail-title]")).toContainText("Предметная съёмка");
  expect(new URL(page.url()).searchParams.get("kind")).toBe("generation");
  expect(new URL(page.url()).searchParams.get("state")).toBe("completed");
});

test("a late parameter read cannot overwrite local edits without a second decision", async ({ page }, info) => {
  const sent = launches(page); let release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route(endpoint, async route => { await held; await route.fulfill({ json: sample("source-1") }); });
  await page.goto("/preview/generate?edit_job=source-1");
  await expect(page.locator(banner)).toHaveAttribute("data-state", "loading");
  await page.locator("#positive-prompt").fill("My newer manual prompt");
  await page.locator("#generation-form").evaluate(form => form.requestSubmit());
  expect(sent).toHaveLength(0);
  release();
  await expect(page.locator(banner)).toHaveAttribute("data-state", "conflict");
  await expect(page.locator("#positive-prompt")).toHaveValue("My newer manual prompt");
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.locator(banner).scrollIntoViewIfNeeded();
    await assertNoViewportOverflow(page, `source conflict ${theme}`);
    await page.screenshot({ path: info.outputPath(`saved-source-conflict-${theme}.png`) });
  }
  await page.locator("#generation-job-source-replace").click();
  await expect(page.locator("#positive-prompt")).toHaveValue("Exact saved source prompt");
  await expect(page.locator(banner)).toHaveAttribute("data-state", "ready");
  expect(sent).toHaveLength(0);
});

test("keep current aborts an in-flight read and retains local text", async ({ page }) => {
  let release; const held = new Promise(resolve => { release = resolve; });
  await page.route(endpoint, async route => { await held; await route.fulfill({ json: sample("source-1") }); });
  await page.goto("/preview/generate?edit_job=source-1");
  await expect(page.locator(banner)).toHaveAttribute("data-state", "loading");
  await page.locator("#positive-prompt").fill("Keep this text");
  await page.locator("#generation-job-source-keep").click(); release();
  await expect(page.locator(banner)).toBeHidden();
  await expect(page.locator("#positive-prompt")).toHaveValue("Keep this text");
  expect(new URL(page.url()).searchParams.has("edit_job")).toBe(false);
});

test("missing parameters block launch, retain the target for retry and reject foreign return URLs", async ({ page }) => {
  const sent = launches(page); let missing = true; const ids = [];
  await page.route(endpoint, route => {
    ids.push(new URLSearchParams(route.request().postData()).get("job_id"));
    return route.fulfill(missing ? { status: 410, json: { error: "Параметры пока недоступны." } } : { json: sample("source-1") });
  });
  await page.goto("/preview/generate?edit_job=source-1&return_to=https://example.invalid/");
  await expect(page.locator(banner)).toHaveAttribute("data-state", "error");
  await expect(page.locator("#generation-job-source-back")).toHaveAttribute("href", "/tasks?task=generation:source-1");
  await page.locator("#generation-form").evaluate(form => form.requestSubmit()); expect(sent).toHaveLength(0);
  expect(new URL(page.url()).searchParams.get("edit_job")).toBe("source-1");
  missing = false; await page.locator("#generation-job-source-retry").click();
  await expect(page.locator(banner)).toHaveAttribute("data-state", "ready");
  expect(ids).toEqual(["source-1", "source-1"]); expect(sent).toHaveLength(0);
});

test("incompatible workflow never silently falls back to the default", async ({ page }) => {
  const sent = launches(page);
  await page.route(endpoint, route => route.fulfill({ json: { ...sample("source-1"), values: { ...sample("source-1").values, generation_workflow: "removed-workflow" } } }));
  await page.goto("/preview/generate?edit_job=source-1");
  await expect(page.locator(banner)).toHaveAttribute("data-state", "error");
  await expect(page.locator("#positive-prompt")).not.toHaveValue("Exact saved source prompt");
  await page.locator("#generation-form").evaluate(form => form.requestSubmit()); expect(sent).toHaveLength(0);
});

test("draft reload keeps edited values and source lineage until an explicit launch", async ({ page }) => {
  const sent = launches(page);
  await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.route(endpoint, route => route.fulfill({ json: sample("source-1") }));
  await page.route("**/generate/run", route => route.fulfill({ status: 400, json: { error: "fixture captured the explicit launch" } }));
  await page.goto("/preview/generate?edit_job=source-1");
  await expect(page.locator(banner)).toHaveAttribute("data-state", "ready");
  await page.locator("#positive-prompt").fill("Edited after importing source");
  await expect.poll(async () => ((await (await page.request.get("/generate/draft")).json()).draft?.values?.positive_prompt || "")).toBe("Edited after importing source");
  await page.reload();
  await expect(page.locator("#positive-prompt")).toHaveValue("Edited after importing source");
  expect(sent).toHaveLength(0);
  await page.locator("#generation-submit").click();
  await expect.poll(() => sent.length).toBe(1);
  const form = new URLSearchParams(sent[0].postData());
  expect(form.get("parent_job_id")).toBe("source-1");
  expect(form.get("positive_prompt")).toBe("Edited after importing source");
});
