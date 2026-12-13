const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");
const row = '[data-task-key="generation:task-image-completed"]';
const listAPI = /\/api\/tasks(?:\?|$)/;

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    sessionStorage.clear();
    window.EventSource = class extends EventTarget { close() {} };
  });
});

test("list stills load without opening source details and fit both themes", async ({ page }, info) => {
  const details = [];
  page.on("request", request => {
    const url = new URL(request.url());
    if (url.pathname === "/api/tasks/detail" && url.searchParams.get("kind") !== "generation_batch") details.push(url.href);
  });
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.goto("/preview/tasks");
    await expect(page.locator(`${row} img`)).toBeVisible();
    await expect.poll(() => page.locator(`${row} img`).evaluate(image => image.complete && image.naturalWidth > 0)).toBe(true);
    await expect(page.locator('[data-task-key="lora_caption:task-caption-completed"] img')).toBeVisible();
    await expect(page.locator('[data-task-key="lora_training:task-training-running"] img')).toHaveAttribute("alt", "Кадр исходного набора обучения");
    await expect(page.locator('[data-task-key="generation:task-video-queued"] video')).toHaveCount(0);
    await assertNoViewportOverflow(page, "task preview list");
    expect(details).toEqual([]);
    await page.screenshot({ path: info.outputPath(`task-previews-${theme}.png`) });
    await page.locator(row).scrollIntoViewIfNeeded();
    await page.screenshot({ path: info.outputPath(`task-previews-visible-${theme}.png`) });
    const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
    expect(violations).toEqual([]);
  }
});

test("derivatives have bounded pixels and bytes, labelled training covers and a static video poster", async ({ page }, info) => {
  const originals = [], derivatives = [];
  page.on("request", request => {
    const path = new URL(request.url()).pathname;
    if (path === "/preview/task-photo.jpg" || path === "/preview/task-video.mp4") originals.push(path);
  });
  page.on("response", response => {
    if (new URL(response.url()).pathname === "/api/tasks/thumbnail") derivatives.push(response);
  });
  await page.goto("/preview/tasks");
  for (const [key, label] of [
    ["generation:task-image-completed", "Результат генерации"],
    ["lora_caption:task-caption-completed", "Исходный кадр описания"],
    ["lora_training:task-training-running", "Кадр исходного набора обучения"],
    ["lora_training:task-training-completed", "Кадр исходного набора обучения"],
    ["generation:task-video-completed", "Первый кадр видео"],
  ]) {
    const item = page.locator(`[data-task-key="${key}"]`);
    await item.scrollIntoViewIfNeeded();
    const img = item.locator("img");
    await expect(img).toHaveAttribute("alt", label);
    await expect(item.locator(".task-row-mark")).toHaveAttribute("title", label);
    if (key.startsWith("lora_training:")) await expect(item.locator(".task-row-secondary")).toHaveText("Обучение LoRA · кадр исходного набора");
    if (key === "generation:task-video-completed") await expect(item.locator(".task-row-secondary")).toContainText("первый кадр видео");
    await expect.poll(() => img.evaluate(image => image.complete && image.naturalWidth > 0)).toBe(true);
    const size = await img.evaluate(image => ({ width: image.naturalWidth, height: image.naturalHeight }));
    expect(Math.max(size.width, size.height)).toBeLessThanOrEqual(160);
    expect(Math.min(size.width, size.height)).toBeGreaterThan(0);
  }
  await expect(page.locator(".task-row video, .task-row audio")).toHaveCount(0);
  expect(originals).toEqual([]);
  expect(derivatives.length).toBeGreaterThanOrEqual(5);
  for (const response of derivatives) {
    expect(response.status()).toBe(200);
    expect(response.headers()["content-type"]).toContain("image/png");
    expect(response.headers()["cache-control"]).toBe("private, no-store");
    expect(response.headers()["cross-origin-resource-policy"]).toBe("same-origin");
    expect((await response.body()).length).toBeLessThanOrEqual(128 * 1024);
  }
  await assertNoViewportOverflow(page, "derivative rows");
  await page.screenshot({ path: info.outputPath("task-thumbnail-video-training.png") });
});

test("changed immutable thumbnail URL replaces pixels while unchanged metadata preserves them", async ({ page }) => {
  let changed = false;
  await page.route(listAPI, async route => {
    const response = await route.fetch(), data = await response.json();
    const target = data.tasks.find(task => task.id === "task-image-completed");
    if (changed) target.preview = data.tasks.find(task => task.id === "task-video-completed").preview;
    await route.fulfill({ json: data });
  });
  await page.goto("/preview/tasks");
  await expect(page.locator(`${row} img`)).toBeVisible();
  await page.locator(`${row} img`).evaluate(img => { window.originalThumbnail = img; });
  await page.locator("[data-task-refresh]").click();
  await expect.poll(() => page.locator(`${row} img`).evaluate(img => img === window.originalThumbnail)).toBe(true);
  changed = true;
  await page.locator("[data-task-refresh]").click();
  await expect(page.locator(`${row} img`)).toHaveAttribute("alt", "Первый кадр видео");
  await expect.poll(() => page.locator(`${row} img`).evaluate(img => img !== window.originalThumbnail && img.complete && img.naturalWidth > 0)).toBe(true);
});

test("training and video thumbnails remain contained at 320px in both themes", async ({ page }, info) => {
  test.skip(info.project.name !== "mobile-390", "one narrow-screen check per browser");
  await page.setViewportSize({ width: 320, height: 700 });
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.goto("/preview/tasks");
    for (const key of ["lora_training:task-training-running", "generation:task-video-completed"]) {
      const item = page.locator(`[data-task-row-key="${key}"]`);
      await item.scrollIntoViewIfNeeded();
      await expect.poll(() => item.locator("img").evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
      const mark = await item.locator(".task-row-mark").boundingBox();
      const action = await item.locator("[data-task-row-action]").boundingBox();
      expect(mark.width).toBeCloseTo(mark.height, 2);
      expect(mark.x + mark.width).toBeLessThan(action.x);
      await assertNoViewportOverflow(page, `${theme} 320px thumbnail`);
      await page.screenshot({ path: info.outputPath(`thumbnail-320-${theme}-${key.split(":")[0]}.png`) });
    }
  }
});

test("hidden, expired and foreign previews are never fetched", async ({ page }) => {
  const fetched = [];
  page.on("request", request => { if (request.url().includes("forbidden-preview")) fetched.push(request.url()); });
  await page.route(listAPI, async route => {
    const response = await route.fetch(), data = await response.json();
    for (const task of data.tasks) task.preview = undefined;
    data.tasks[0].preview = { url: "/forbidden-preview-sensitive", sensitive: true, expires_unix: Date.now() + 60000 };
    data.tasks[1].preview = { url: "/forbidden-preview-expired", sensitive: false, expires_unix: Date.now() - 1 };
    data.tasks[2].preview = { url: "https://example.invalid/forbidden-preview-external", sensitive: false, expires_unix: Date.now() + 60000 };
    await route.fulfill({ json: data });
  });
  await page.goto("/preview/tasks");
  await expect(page.locator("[data-task-count]")).toContainText("11");
  await expect(page.locator(".task-row img")).toHaveCount(0);
  expect(fetched).toEqual([]);
});

test("failed image keeps row size and selection", async ({ page }) => {
  let missing = true;
  await page.route("**/api/tasks/thumbnail?**", route => missing ? route.fulfill({ status: 404, body: "missing" }) : route.continue());
  await page.goto("/preview/tasks");
  await expect(page.locator(`${row} .task-row-mark svg`)).toBeVisible();
  await expect(page.locator(`${row} img`)).toHaveCount(0);
  const mark = await page.locator(`${row} .task-row-mark`).boundingBox();
  expect(mark.width).toBeCloseTo(mark.height, 2);
  expect(mark.width).toBeGreaterThanOrEqual(36);
  await page.locator(row).click();
  await expect(page.locator("[data-task-inspector]")).toBeVisible();
  await page.locator("[data-task-close]").click();
  await expect(page.locator(row)).toBeFocused();
  missing = false;
  await page.locator("[data-task-refresh]").click();
  await expect.poll(() => page.locator(`${row} img`).evaluate(image => image.complete && image.naturalWidth > 0)).toBe(true);
});

test("media-only refresh preserves nodes then removes revoked preview", async ({ page }) => {
  await page.clock.install();
  let reads = 0, hidden = false;
  await page.route(listAPI, async route => {
    reads++;
    const response = await route.fetch(), data = await response.json();
    if (hidden) data.tasks.find(task => task.id === "task-image-completed").preview = undefined;
    await route.fulfill({ json: data });
  });
  await page.goto("/preview/tasks");
  await expect(page.locator(`${row} img`)).toBeVisible();
  await page.locator(`${row} img`).evaluate(image => { window.fixtureImage = image; });
  await page.locator(row).focus();
  await page.clock.runFor(30001);
  await expect.poll(() => reads).toBe(2);
  await expect.poll(() => page.locator(`${row} img`).evaluate(image => image === window.fixtureImage)).toBe(true);
  await expect(page.locator(row)).toBeFocused();
  hidden = true;
  await page.clock.runFor(30001);
  await expect(page.locator(`${row} img`)).toHaveCount(0);
  await expect(page.locator(row)).toBeFocused();
});

test("preview expiry removes pixels without waiting for another list response", async ({ page }) => {
  await page.clock.install();
  let reads = 0;
  await page.route(listAPI, async route => {
    reads++;
    const response = await route.fetch(), data = await response.json();
    data.tasks.find(task => task.id === "task-image-completed").preview.expires_unix = await page.evaluate(() => Date.now() + 4000);
    await route.fulfill({ json: data });
  });
  await page.goto("/preview/tasks");
  await expect(page.locator(`${row} img`)).toBeVisible();
  await page.clock.runFor(4001);
  await expect(page.locator(`${row} img`)).toHaveCount(0);
  expect(reads).toBe(1);
});

test("background media checks pause with the page and resume with a fresh list", async ({ page }) => {
  await page.clock.install();
  let reads = 0;
  page.on("request", request => { if (new URL(request.url()).pathname === "/api/tasks") reads++; });
  await page.goto("/preview/tasks");
  await expect(page.locator(`${row} img`)).toBeVisible();
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide")));
  await page.clock.runFor(90001);
  expect(reads).toBe(1);
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow")));
  await expect.poll(() => reads).toBe(2);
  await expect(page.locator(`${row} img`)).toBeVisible();
});
