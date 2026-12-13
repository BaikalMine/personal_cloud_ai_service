const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");
const job = (index, extra = {}) => ({
  job_id: `recent-${index}`, state: "completed", template_id: "text-to-image", model_name: "Krea2 portrait", seed: 42,
  prompt: "Мягкий дневной свет, спокойный портрет.", message: "Результат сохранён.", retryable: true, duration_seconds: 15,
  created_at: new Date(Date.parse("2026-09-01T07:10:00Z") - index * 60000).toISOString(), updated_at: "2026-09-01T07:11:00Z",
  preview: { url: `/api/tasks/thumbnail?kind=generation&id=recent-${index}&ref=fixture-v1&sensitive=0`, source_type: "image", sensitive: false, expires_unix: Date.parse("2026-09-02T07:10:00Z") },
  media: [{ id: 700 + index, media_type: "image", url: `/preview/studio-result.jpg?media=${index}`, filename: `portrait-${index}.jpg`, sensitive: false }], ...extra,
});
const batch = (id = "recent-batch", size = 20) => ({
  batch_id: id, mode: "parameter", template_id: "text-to-image", parameter_name: "steps", parameter_label: "Шаги", model_name: "Krea2",
  state: "completed", total_count: size, finished_count: size, completed_count: size, progress_percent: 100, winner_job_id: "recent-100",
  created_at: "2026-09-01T07:12:00Z", jobs: Array.from({ length: size }, (_, i) => job(100 + i, { batch_id: id, batch_position: i + 1, experiment_value: String(7 + i) })), differences: [],
});
const tiles = page => page.locator("#generation-recent-list [data-recent-key]");
const inspector = page => page.locator("#generation-recent-inspector");
const selectedCard = page => page.locator("#generation-variant-list .generation-single-view > .generation-single-stage > [data-job-id]");
async function wire(page, { blank = false } = {}) {
  const state = { jobs: Array.from({ length: 30 }, (_, i) => job(i)), batches: [], olderBatches: [], reads: 0, status: 200, detailStatus: 200, thumbs: [], originals: [], errors: [] };
  await installPreviewClock(page);
  page.on("pageerror", error => state.errors.push(error.message));
  page.on("dialog", dialog => dialog.type() === "beforeunload" ? dialog.accept() : dialog.dismiss());
  page.on("request", request => { if (request.url().includes("?media=")) state.originals.push(request.url()); });
  await page.addInitScript(() => {
    window.recentStreams = [];
    window.EventSource = class extends EventTarget { constructor(url) { super(); this.url = String(url); this.closed = false; window.recentStreams.push(this); } close() { this.closed = true; } };
  });
  if (blank) await page.addInitScript(() => {
    const observer = new MutationObserver(() => {
      const root = document.querySelector("[data-comfy-generation]");
      if (!root) return;
      root.dataset.previewOutput = "";
      observer.disconnect();
    });
    observer.observe(document, { childList: true, subtree: true });
  });
  await page.route("**/generate/jobs", route => { state.reads++; return route.fulfill({ status: state.status, json: state.status === 200 ? { jobs: state.jobs, revision: state.reads } : { error: "Не удалось обновить задания." } }); });
  await page.route("**/generate/batches", route => route.fulfill({ json: { batches: state.batches } }));
  await page.route("**/generate/variants", route => route.fulfill({ json: { variants: [] } }));
  await page.route("**/generate/jobs/detail?**", route => {
    const id = new URL(route.request().url()).searchParams.get("job_id");
    return route.fulfill({ json: { job: [...state.jobs, ...state.batches.flatMap(value => value.jobs), ...state.olderBatches.flatMap(value => value.jobs)].find(value => value.job_id === id), transitions: [] } });
  });
  await page.route("**/api/tasks/detail?**", route => {
    const id = new URL(route.request().url()).searchParams.get("id"), value = [...state.batches, ...state.olderBatches].find(value => value.batch_id === id);
    return route.fulfill({ status: state.detailStatus, json: state.detailStatus === 200 ? { kind: "generation_batch", id, batch: value } : { error: "Пакет не прочитан." } });
  });
  await page.route("**/api/tasks/thumbnail?**", async route => {
    state.thumbs.push(route.request().url());
    const url = new URL("/preview/studio-result.jpg", route.request().url()).href;
    await route.fulfill({ response: await route.fetch({ url }) });
  });
  return state;
}
async function open(page, query = "") {
  await page.goto(`/preview/generate${query}`); await settlePage(page);
  if (page.viewportSize().width < 900 && !await inspector(page).isVisible()) await page.locator("#studio-result-tab").click();
  await expect.poll(() => page.evaluate(() => window.recentStreams.some(stream => !stream.closed && stream.url.includes("/generate/jobs/events")))).toBe(true);
}
async function refresh(page, state) {
  const before = state.reads;
  await page.evaluate(() => window.recentStreams.filter(stream => !stream.closed && stream.url.includes("/generate/jobs/events")).forEach(stream => stream.dispatchEvent(new MessageEvent("jobs", { data: "{}" }))));
  await expect.poll(() => state.reads).toBeGreaterThan(before);
}
async function configure(page) { if (page.viewportSize().width < 900) await page.locator("#studio-configure-tab").click(); }
async function result(page) { if (page.viewportSize().width < 900 && !await inspector(page).isVisible()) await page.locator("#studio-result-tab").click(); }

for (const theme of ["dark", "light"]) test.describe(theme, () => {
  test.use({ colorScheme: theme });
  test("many launches render only eight static covers and one selected run", async ({ page }, info) => {
    const state = await wire(page); state.batches = [batch()]; state.jobs.push(...state.batches[0].jobs);
    await open(page);
    await expect(tiles(page)).toHaveCount(8); await expect(tiles(page).first()).toHaveAttribute("data-recent-key", "batch:recent-batch");
    await expect(page.locator("#generation-recent-list video")).toHaveCount(0); await expect(inspector(page)).toBeHidden();
    expect(state.originals).toHaveLength(0);
    await expect.poll(() => tiles(page).first().locator("img").evaluate(image => image.naturalWidth)).toBeGreaterThan(0);
    await page.locator('[data-recent-key="job:recent-0"]').click();
    await expect(selectedCard(page)).toHaveCount(1); await expect(selectedCard(page)).toHaveAttribute("data-job-id", "recent-0");
    await expect(inspector(page)).toHaveAttribute("aria-modal", "true");
    await expect.poll(() => selectedCard(page).locator("img").evaluate(image => image.naturalWidth)).toBeGreaterThan(0);
    expect(state.originals.every(url => url.endsWith("?media=0"))).toBe(true);
    await expect(page.locator("#generation-recent-task")).toHaveAttribute("href", "/tasks?task=generation%3Arecent-0");
    await expect(inspector(page)).toHaveAttribute("aria-modal", "true");
    await expect(page.locator("#generation-recent-all")).toHaveAttribute("href", "/tasks");
    expect((await page.locator(".generation-history-toolbar").boundingBox()).height).toBeLessThan(130);
    await assertNoViewportOverflow(page, "compact recent selection");
    await page.screenshot({ path: info.outputPath(`recent-viewport-${theme}.png`) });
    await inspector(page).screenshot({ path: info.outputPath(`recent-selected-${theme}.png`) });
    expect(state.errors).toEqual([]);
  });

  test("selection survives newer launches and keyboard navigation leaves the draft alone", async ({ page }) => {
    const state = await wire(page); await open(page); await configure(page);
    await page.locator("#positive-prompt").fill("Мой новый незавершённый замысел"); await result(page);
    await tiles(page).last().click();
    await selectedCard(page).locator("img").evaluate(image => { image.dataset.retained = "yes"; });
    state.jobs = [...Array.from({ length: 15 }, (_, i) => job(-i - 1)), ...state.jobs]; await refresh(page, state);
    await expect(tiles(page)).toHaveCount(8); await expect(tiles(page).last()).toHaveAttribute("data-recent-key", "job:recent-7");
    await expect(selectedCard(page).locator("img")).toHaveAttribute("data-retained", "yes");
    await page.locator("#generation-recent-close").click();
    await tiles(page).first().focus(); await page.keyboard.press("End"); await expect(tiles(page).last()).toBeFocused();
    await page.keyboard.press("Home"); await expect(tiles(page).first()).toBeFocused();
    await page.keyboard.press("ArrowRight"); await expect(tiles(page).nth(1)).toBeFocused();
    await page.keyboard.press("Enter"); await expect(page.locator("#generation-recent-title")).toBeFocused();
    await page.locator("#generation-recent-close").click(); await expect(inspector(page)).toBeHidden();
    await expect(page.locator("#generation-recent-list :focus")).toHaveCount(1);
    await configure(page); await expect(page.locator("#positive-prompt")).toHaveValue("Мой новый незавершённый замысел");
    expect(state.errors).toEqual([]);
  });

  test("an old twenty-variant batch opens in the focused viewer", async ({ page }) => {
    const state = await wire(page); state.olderBatches = [batch("older-batch")];
    await open(page, "?batch=older-batch");
    await expect(page.locator("#generation-variant-list .generation-job--batch")).toHaveCount(20);
    await expect(tiles(page)).toHaveCount(8); await expect(tiles(page).first()).toHaveAttribute("aria-pressed", "true");
    await expect(inspector(page)).toHaveAttribute("role", "dialog");
    await expect(page.locator("#generation-recent-title")).toHaveText("Результаты пакета");
    const geometry = await inspector(page).evaluate(node => ({ height: node.clientHeight, viewport: innerHeight }));
    expect(geometry.height).toBeLessThanOrEqual(geometry.viewport);
    await expect(page.locator("#generation-recent-task")).toHaveAttribute("href", "/tasks?task=generation_batch%3Aolder-batch");
    await expect(page.locator(".generation-batch-slide:not([hidden])")).toHaveCount(1);
    await assertNoViewportOverflow(page, "focused twenty variant batch");
    await page.keyboard.press("Escape");
    await expect(inspector(page)).toBeHidden();
    expect(state.errors).toEqual([]);
  });

  test("sensitive and expired covers do not fetch bytes before an explicit reveal", async ({ page }) => {
    const state = await wire(page);
    state.jobs = [job(0, { preview: { ...job(0).preview, sensitive: true }, media: [{ ...job(0).media[0], sensitive: true }] }), job(1, { preview: { ...job(1).preview, expires_unix: 1 } })];
    await open(page); await expect(tiles(page)).toHaveCount(2); await expect(page.locator("#generation-recent-list img")).toHaveCount(0);
    expect(state.thumbs).toHaveLength(0); expect(state.originals).toHaveLength(0);
    await tiles(page).first().click(); await expect(selectedCard(page).locator("img")).not.toHaveAttribute("src", /.+/);
    expect(state.originals).toHaveLength(0);
    await selectedCard(page).locator(".generation-job-preview").click();
    await expect.poll(() => state.originals.length).toBe(1); await expect(page.locator("#generation-lightbox")).toBeHidden();
    await selectedCard(page).locator(".generation-job-preview").click(); await expect(page.locator("#generation-lightbox")).toBeVisible();
    expect(state.errors).toEqual([]);
  });

  test("the last result survives an unknown launch and clears only after acceptance", async ({ page }) => {
    const state = await wire(page, { blank: true });
    let requestID, accepted = false, posts = 0;
    await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
    await page.route("**/generate/run", async route => { posts++; requestID = new URLSearchParams(route.request().postData()).get("client_request_id"); await route.abort("failed"); });
    await page.route("**/generate/submission?**", route => route.fulfill(accepted
      ? { json: { request_id: requestID, kind: "single", job_id: "recent-accepted-0001", state: "submitting", dispatch_waiting: true, message: "Задание сохранено." } }
      : { status: 404, json: { request_id: requestID, state: "unknown", request_closed: false } }));
    await open(page); await tiles(page).first().click(); await expect(selectedCard(page)).toHaveAttribute("data-job-id", "recent-0");
    await page.locator("#generation-recent-close").click();
    await configure(page); await page.locator("#positive-prompt").fill("Новый портрет в дневном свете");
    await page.locator("#generation-submit").click();
    await expect(page.locator("#generation-result")).toHaveAttribute("data-submission-state", "recovering");
    await expect(page.locator("#generation-result")).toBeVisible(); await expect(inspector(page)).toBeHidden();
    await expect(tiles(page).first()).toHaveAttribute("data-recent-key", "job:recent-0");
    accepted = true; await page.locator("#generation-retry").click();
    await expect(inspector(page)).toBeHidden(); await expect(selectedCard(page)).toHaveCount(0);
    await expect(page.locator("#generation-open-task")).toHaveAttribute("href", /generation%3Arecent-accepted-0001/);
    expect(posts).toBe(1); expect(state.errors).toEqual([]);
  });

  test("a rejected launch keeps the previous result and its error visible", async ({ page }) => {
    const state = await wire(page, { blank: true }); let requestID;
    await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
    await page.route("**/generate/run", route => {
      requestID = new URLSearchParams(route.request().postData()).get("client_request_id");
      return route.fulfill({ status: 400, json: { error: "Модель временно недоступна." } });
    });
    await page.route("**/generate/submission/close", route => route.fulfill({ json: { request_id: requestID, kind: "single", state: "cancelled", request_closed: true } }));
    await open(page); await configure(page); await page.locator("#positive-prompt").fill("Новая композиция у окна");
    await page.locator("#generation-submit").click();
    await expect(page.locator("#generation-result")).toHaveAttribute("data-submission-state", "finished");
    await expect(page.locator("#generation-status")).toBeVisible(); await expect(page.locator("#generation-status")).toContainText("Модель временно недоступна");
    await expect(inspector(page)).toBeHidden(); await expect(tiles(page)).toHaveCount(8);
    expect(state.errors).toEqual([]);
  });

  test("empty and failed histories recover without rendering every result", async ({ page }) => {
    const state = await wire(page, { blank: true }); state.jobs = [];
    await open(page); await expect(page.locator("#generation-recent-list")).toContainText("Недавних запусков пока нет");
    await expect(page.locator("#studio-result-empty")).toBeVisible();
    state.status = 503; await refresh(page, state); await expect(page.locator("#generation-history-error")).toBeVisible();
    state.status = 200; state.jobs = [job(0)]; await page.locator("#generation-history-refresh").click();
    await expect(tiles(page)).toHaveCount(1); await expect(page.locator("#generation-history-error")).toBeHidden();
    await tiles(page).first().click(); await expect(inspector(page)).toBeVisible();
    const axe = await new AxeBuilder({ page }).include("#generation-recent-inspector").analyze();
    expect(axe.violations.filter(value => ["serious", "critical"].includes(value.impact))).toEqual([]);
  });

  test("long results reflow at 320px and 200 percent zoom", async ({ page }, info) => {
    test.skip(info.project.name !== "desktop-1440", "One viewport owner covers the extra responsive sizes.");
    const state = await wire(page); state.batches = [batch()];
    state.jobs[0].model_name = "VeryLongCheckpointNameWithoutSpacesForARecentGenerationModel";
    state.jobs[0].prompt = "Подробный сохранённый замысел с длинным описанием. ".repeat(30);
    await page.setViewportSize({ width: 320, height: 800 }); await open(page);
    await page.locator('[data-recent-key="job:recent-0"]').click();
    await assertNoViewportOverflow(page, "recent result at 320px");
    await page.locator("#generation-recent-close").click();
    await page.locator('[data-recent-key="batch:recent-batch"]').click();
    await assertNoViewportOverflow(page, "recent batch at 320px");
    await page.locator("#generation-recent-inspector").screenshot({ path: info.outputPath(`recent-320-${theme}.png`) });
    // A 1280x900 viewport at 200% has a 640x450 CSS layout viewport.
    await page.setViewportSize({ width: 640, height: 450 });
    await result(page);
    await assertNoViewportOverflow(page, "recent batch at 200 percent");
    await page.locator("#generation-recent-close").click();
    await page.locator('[data-recent-key="job:recent-0"]').click();
    await assertNoViewportOverflow(page, "recent result at 200 percent");
    await inspector(page).screenshot({ path: info.outputPath(`recent-zoom-${theme}.png`) });
    const close = await page.locator("#generation-recent-close").boundingBox();
    expect(close.width).toBeGreaterThanOrEqual(44); expect(close.height).toBeGreaterThanOrEqual(44);
    expect(state.errors).toEqual([]);
  });

  test("a removed selection clears media and restores focus to the strip", async ({ page }) => {
    const state = await wire(page); await open(page); await tiles(page).first().click();
    await page.locator("#generation-batch-viewer-more").focus(); state.jobs = state.jobs.slice(1); await refresh(page, state);
    await expect(inspector(page)).toBeHidden(); await expect(selectedCard(page)).toHaveCount(0); await expect(tiles(page).first()).toBeFocused();
    state.status = 403; await refresh(page, state); await expect(tiles(page)).toHaveCount(0);
    await expect(page.locator("#generation-history-login")).toBeVisible();
    const reads = state.reads; await page.evaluate(() => window.dispatchEvent(new Event("pageshow"))); expect(state.reads).toBe(reads);
  });
});
