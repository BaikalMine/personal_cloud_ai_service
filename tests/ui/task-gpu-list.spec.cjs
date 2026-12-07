const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");

const endpoint = "**/api/tasks/gpu-snapshots?**";
const key = "generation:task-video-queued";
const rowSelector = key => `[data-task-key="${key}"]`;
const row = page => page.locator(rowSelector(key));
const position = page => row(page).locator("[data-task-row-gpu-position]");
const message = page => row(page).locator("[data-task-row-gpu-message]");
const projects = new Set(["mobile-390", "desktop-1440"]);
const keysOf = route => new URL(route.request().url()).searchParams.getAll("task");
function reply(keys, rank = 2) {
  const snapshot_at = "2099-01-01T12:00:00Z";
  return { snapshot_at, tasks: keys.map(key => {
    const [kind, id] = key.split(":");
    return { kind, id, available: true, gpu: rank === null ? null : { code: "gpu_in_use", position: rank, snapshot_at } };
  }) };
}
async function open(page, search = "MiniMax") {
  await page.goto(`/preview/tasks${search ? `?search=${encodeURIComponent(search)}` : ""}`);
  await expect(row(page)).toBeVisible();
  await row(page).scrollIntoViewIfNeeded();
  await expect(position(page)).toHaveText("Очередь GPU: 2");
}
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    sessionStorage.clear();
    window.EventSource = class extends EventTarget { close() {} };
  });
});

test("row GPU evidence fits both themes and retains source state and actions", async ({ page }, info) => {
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme }); await open(page, "");
    await expect(message(page)).toHaveText("GPU занят другой задачей");
    await expect(row(page).locator(".task-state")).toHaveText("Ожидание ресурсов");
    await expect(row(page).locator("[data-task-row-gpu-time]")).toContainText("Проверено");
    await expect(row(page)).toHaveAttribute("aria-label", /Очередь GPU: 2/);
    await expect(page.locator(`[data-task-row-key="${key}"] [data-task-row-action]`)).toBeEnabled();
    await expect(row(page).locator("progress, [role=progressbar], [aria-live], [role=status]")).toHaveCount(0);
    await assertNoViewportOverflow(page, `${theme} GPU rows`);
    await page.screenshot({ path: info.outputPath(`task-gpu-list-${theme}.png`) });
    const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(v => ["serious", "critical"].includes(v.impact));
    expect(violations).toEqual([]);
  }
});

test("320px GPU rows and cancellation remain usable", async ({ page }, info) => {
  test.skip(info.project.name !== "mobile-390", "single narrow-screen matrix");
  await page.setViewportSize({ width: 320, height: 740 });
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme }); await open(page);
    await assertNoViewportOverflow(page, `320px GPU ${theme}`);
    await page.screenshot({ path: info.outputPath(`task-gpu-list-320-${theme}.png`) });
    await page.locator(`[data-task-row-key="${key}"] [data-task-row-action]`).click();
    await expect(page.locator("[data-task-confirm]")).toBeVisible();
    await assertNoViewportOverflow(page, "320px cancel with GPU evidence");
    await page.locator("[data-task-confirm-back]").click(); await page.locator("[data-task-close]").click();
  }
});

test("one list poll updates ranks independently without per-row detail requests", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "lifecycle checks on phone and desktop");
  await page.clock.install();
  let reads = 0, listReads = 0, detailReads = 0, singleReads = 0;
  page.on("request", request => {
    const path = new URL(request.url()).pathname;
    if (path === "/api/tasks") listReads++;
    if (path === "/api/tasks/detail") detailReads++;
    if (path === "/api/tasks/gpu") singleReads++;
  });
  await page.route(endpoint, route => { reads++; return route.fulfill({ json: reply(keysOf(route), reads === 1 ? 2 : 1) }); });
  await open(page); await row(page).evaluate(node => node.focus({ preventScroll: true }));
  const initialList = listReads;
  const before = await row(page).evaluate(node => {
    window.__gpuRow = node;
    return { scroll: window.scrollY, height: node.getBoundingClientRect().height, top: node.getBoundingClientRect().top };
  });
  await page.clock.runFor(5000);
  await expect(position(page)).toHaveText("Очередь GPU: 1");
  expect(reads).toBe(2); expect(listReads).toBe(initialList); expect(detailReads).toBe(0); expect(singleReads).toBe(0);
  expect(await row(page).evaluate(node => node === window.__gpuRow)).toBe(true);
  expect(await row(page).evaluate(node => ({ scroll: window.scrollY, height: node.getBoundingClientRect().height, top: node.getBoundingClientRect().top }))).toEqual(before);
  await expect(row(page)).toBeFocused();
  await expect(row(page).locator(".task-state")).toHaveText("Ожидание ресурсов");
});

test("slow future-clock replies lose ranks at the age bound and recover", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "lifecycle checks on phone and desktop");
  await page.clock.install(); let reads = 0, release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route(endpoint, async route => {
    reads++; if (reads === 2) await held;
    await route.fulfill({ json: reply(keysOf(route), reads === 1 ? 2 : 1) });
  });
  await open(page); await page.clock.runFor(5000); await expect.poll(() => reads).toBe(2);
  await page.clock.runFor(10001);
  await expect(position(page)).toBeHidden(); await expect(message(page)).toContainText("устарели");
  await expect(row(page)).not.toHaveAttribute("aria-label", /Очередь GPU:/);
  release(); await page.clock.runFor(200);
  await expect(position(page)).toBeHidden();
  await page.clock.runFor(5000); await expect(position(page)).toHaveText("Очередь GPU: 1");
});

test("GPU-only failure preserves cancellation and manual refresh restores evidence", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "lifecycle checks on phone and desktop");
  await page.clock.install(); let reads = 0, failing = true;
  await page.route(endpoint, route => {
    reads++;
    return reads > 1 && failing ? route.fulfill({ status: 503, json: { error: "fixture" } }) : route.fulfill({ json: reply(keysOf(route), 2) });
  });
  await open(page); await page.clock.runFor(5000);
  await expect(message(page)).toContainText("не удалось обновить"); await expect(position(page)).toBeHidden();
  await expect(page.locator(`[data-task-row-key="${key}"] [data-task-row-action]`)).toBeEnabled();
  await expect(row(page).locator(".task-state")).toHaveText("Ожидание ресурсов");
  failing = false;
  await page.locator("[data-task-refresh]").click();
  await row(page).scrollIntoViewIfNeeded(); await expect(position(page)).toHaveText("Очередь GPU: 2");
});

test("page pause and mobile inspector pause list reads until fresh return", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "lifecycle checks on phone and desktop");
  await page.clock.install(); let reads = 0;
  await page.route(endpoint, route => { reads++; return route.fulfill({ json: reply(keysOf(route)) }); });
  await open(page);
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide")));
  const paused = reads; await expect(position(page)).toBeHidden(); await page.clock.runFor(15000); expect(reads).toBe(paused);
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow")));
  await expect(position(page)).toHaveText("Очередь GPU: 2"); expect(reads).toBeGreaterThan(paused);
  await row(page).click(); await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 2");
  const selected = reads; await page.clock.runFor(6000);
  if (info.project.name === "mobile-390") {
    expect(reads).toBe(selected); await expect(position(page)).toBeHidden();
  } else expect(reads).toBeGreaterThan(selected);
  await page.locator("[data-task-close]").click(); await expect(position(page)).toHaveText("Очередь GPU: 2");
});

test("scroll and closed groups restrict batches to visible source rows", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "viewport checks on phone and desktop");
  const requested = [];
  await page.route(endpoint, route => { requested.push(keysOf(route)); return route.fulfill({ json: reply(keysOf(route)) }); });
  await open(page, "");
  expect(requested.flat().some(key => key.includes("task-batch-variant"))).toBe(false);
  const batch = page.locator('[data-task-batch="task-batch-preview"]');
  await batch.locator("summary").click();
  const child = page.locator(rowSelector("generation:task-batch-variant-2"));
  await child.scrollIntoViewIfNeeded();
  await expect(child.locator("[data-task-row-gpu-position]")).toHaveText("Очередь GPU: 2");
  await expect.poll(() => requested.at(-1).includes("generation:task-batch-variant-2")).toBe(true);
  expect(requested.at(-1)).not.toContain(key);
  await expect(position(page)).toBeHidden();
  await batch.locator("summary").click();
  await expect.poll(() => requested.at(-1).some(key => key.includes("task-batch-variant"))).toBe(false);
  expect(requested.every(keys => keys.length > 0 && keys.length <= 32 && new Set(keys).size === keys.length)).toBe(true);
});

test("late reply for a replaced viewport cannot restore its old position", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "viewport checks on phone and desktop");
  await page.clock.install(); let reads = 0, release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route(endpoint, async route => {
    reads++; const number = reads;
    if (number === 2) await held;
    await route.fulfill({ json: reply(keysOf(route), number === 2 ? 99 : 2) }).catch(() => {});
  });
  await open(page, ""); await page.clock.runFor(5000); await expect.poll(() => reads).toBeGreaterThanOrEqual(2);
  await page.locator(rowSelector("generation:task-generation-expired")).scrollIntoViewIfNeeded();
  await page.clock.runFor(200); release(); await page.clock.runFor(200);
  await expect(position(page)).toBeHidden(); await expect(row(page)).not.toHaveAttribute("aria-label", /99/);
  await row(page).scrollIntoViewIfNeeded(); await page.clock.runFor(200); await expect(position(page)).toHaveText("Очередь GPU: 2");
});

test("missing source revalidates the list and permission loss clears all private rows", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "access checks on phone and desktop");
  await page.clock.install(); let reads = 0, listReads = 0, deny = false;
  page.on("request", request => { if (new URL(request.url()).pathname === "/api/tasks") listReads++; });
  await page.route(endpoint, route => {
    if (deny) return route.fulfill({ status: 403, json: { error: "task_access_denied" } });
    reads++; const response = reply(keysOf(route));
    if (reads === 2) response.tasks.forEach(entry => { entry.available = false; entry.gpu = null; });
    return route.fulfill({ json: response });
  });
  await open(page); const before = listReads; await page.clock.runFor(5000);
  await expect.poll(() => listReads).toBeGreaterThan(before); await expect(position(page)).toBeHidden();
  deny = true;
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide")));
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow")));
  await expect(row(page)).toHaveCount(0); await expect(page.locator("[data-task-error]")).toBeVisible();
  const stopped = reads; await page.clock.runFor(15000); expect(reads).toBe(stopped);
});

test("GPU-only updates preserve preview image nodes", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "media stability checks on phone and desktop");
  await page.clock.install(); let reads = 0;
  await page.route(endpoint, route => { reads++; return route.fulfill({ json: reply(keysOf(route), reads) }); });
  await page.goto("/preview/tasks?search=task-image-completed");
  const imageRow = page.locator(rowSelector("generation:task-image-completed"));
  await imageRow.scrollIntoViewIfNeeded();
  await expect.poll(() => imageRow.locator("img").evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
  await expect(imageRow.locator("[data-task-row-gpu-position]")).toContainText("Очередь GPU:");
  await imageRow.locator("img").evaluate(img => { window.__gpuPreview = img; });
  await imageRow.focus(); await page.clock.runFor(5000);
  await expect.poll(() => reads).toBeGreaterThan(1);
  expect(await imageRow.locator("img").evaluate(img => img === window.__gpuPreview)).toBe(true);
  await expect(imageRow).toBeFocused();
});

test("a series-only viewport makes no GPU reads", async ({ page }, info) => {
  test.skip(!projects.has(info.project.name), "aggregate checks on phone and desktop");
  await page.clock.install(); let reads = 0;
  page.on("request", request => { if (new URL(request.url()).pathname.startsWith("/api/tasks/gpu")) reads++; });
  await page.goto("/preview/tasks?kind=lora_caption_series");
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено серий: 43");
  await page.clock.runFor(6000); expect(reads).toBe(0);
  await expect(page.locator("[data-task-row-gpu]:visible")).toHaveCount(0);
});
