const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { settlePage, assertNoViewportOverflow, expectFocusInside } = require("./helpers.cjs");

async function setup(page, request) {
  await page.clock.install({ time: new Date("2026-09-01T07:14:00Z") });
  await page.addInitScript(() => {
    window.__contentStreams = [];
    window.EventSource = class {
      constructor(url) { this.url = url; this.listeners = {}; window.__contentStreams.push(this); }
      addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
      close() { this.closed = true; }
      emit(type, data) { (this.listeners[type] || []).forEach(fn => fn({ data })); }
    };
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async value => { window.__copied = value; } } });
  });
  const fixture = await (await request.get("/preview/content")).text();
  let payload = fixture, code = 200, reads = 0;
  await page.route("**/preview/content?live=1", async route => { reads++; await route.fulfill({ status: code, contentType: "text/html", body: payload }); });
  await page.goto("/preview/content"); await settlePage(page);
  return {
    fixture, reads: () => reads, status: value => { code = value; }, payload: value => { payload = value; },
    emit: () => page.evaluate(() => window.__contentStreams.find(stream => !stream.closed && stream.url.startsWith("/admin/content/events")).emit("content", "46")),
    refresh: async () => { await page.locator("[data-content-refresh]").click(); await expect(page.locator("[data-admin-content-page]")).toHaveAttribute("data-content-state", "ready"); },
  };
}

for (const theme of ["light", "dark"]) {
  test("content " + theme + " hierarchy, inspector, copy and accessibility", async ({ page, request }, info) => {
    await page.emulateMedia({ colorScheme: theme });
    await setup(page, request);
    await expect(page.locator("h1")).toHaveText("AI-контент");
    await expect(page.locator("[data-content-task-key]")).toHaveCount(4);
    await expect(page.locator("[data-admin-content-gallery]")).not.toContainText("Editorial portrait");
    expect(await page.locator(".content-gallery-preview img").first().evaluate(image => image.complete && image.naturalWidth > 0)).toBe(true);
    const clipped = await page.locator(".content-gallery-preview img").first().evaluate(image => {
      const frame = image.parentElement.getBoundingClientRect(), media = image.getBoundingClientRect();
      return media.width > frame.width + 1 || media.height > frame.height + 1 || getComputedStyle(image).objectFit !== "contain";
    });
    expect(clipped).toBe(false);
    await assertNoViewportOverflow(page, "content " + theme);
    const a11y = await new AxeBuilder({ page }).include("main").analyze();
    expect(a11y.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
    await page.screenshot({ path: info.outputPath("content-" + theme + ".png"), fullPage: true });
    const open = page.locator('[data-content-task-key="job-preview-krea"] .content-task-title');
    await open.focus(); await page.keyboard.press("Enter");
    await expectFocusInside(page, "#content-detail-dialog");
    await expect(page.getByRole("tab", { name: "Результат", exact: true })).toHaveAttribute("aria-selected", "true");
    await expect(page.locator("#content-detail-body img")).toBeVisible();
    await page.screenshot({ path: info.outputPath("content-result-" + theme + ".png") });
    await page.getByRole("tab", { name: "Промпт", exact: true }).focus(); await page.keyboard.press("Enter");
    await expect(page.getByRole("heading", { name: "Ответ ассистента", exact: true })).toBeVisible();
    await page.locator('[data-content-copy="#content-assistant-original-job-preview-krea"]').click();
    await expect.poll(() => page.evaluate(() => window.__copied)).toBe("Девушка показывает флакон духов");
    await expect(page.locator("[data-content-copy-status]")).toHaveText("Скопировано");
    await page.getByRole("tab", { name: "Промпт", exact: true }).focus(); await page.keyboard.press("ArrowRight");
    await expect(page.getByRole("tab", { name: "Этапы", exact: true })).toHaveAttribute("aria-selected", "true");
    await expect(page.getByRole("heading", { name: "Стадии задания" })).toBeVisible();
    await page.keyboard.press("End"); await expect(page.getByRole("tab", { name: "Данные", exact: true })).toBeFocused();
    await expect(page.locator(".content-metadata")).toContainText("284797972294826");
    const detailA11y = await new AxeBuilder({ page }).include("#content-detail-dialog").analyze();
    expect(detailA11y.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
    await page.screenshot({ path: info.outputPath("content-data-" + theme + ".png") });
    await page.keyboard.press("Escape");
    await expect(open).toBeFocused();
  });
}

test("content preserves selected pane, focus, media nodes and retention disclosure on revisions", async ({ page, request }) => {
  const f = await setup(page, request);
  await page.locator(".content-retention > summary").click();
  await page.locator('[data-content-task-key="job-preview-krea"] .content-gallery-preview').click();
  await page.locator("#content-detail-body img").evaluate(image => { image.dataset.sentinel = "original"; });
  await page.getByRole("tab", { name: "Данные", exact: true }).click();
  await page.locator('[data-content-copy="#content-detail-metadata-job-preview-krea"]').focus();
  const updated = await page.evaluate(html => {
    const doc = new DOMParser().parseFromString(html, "text/html");
    for (const item of doc.querySelectorAll('[data-content-task-key="job-preview-krea"], [data-content-task-detail-key="job-preview-krea"]')) item.dataset.contentVersion = "46";
    doc.querySelector("[data-content-retention] strong").textContent = "999";
    return doc.documentElement.outerHTML;
  }, f.fixture);
  f.payload(updated); await f.emit();
  await expect(page.locator('[data-content-task-key="job-preview-krea"]')).toHaveAttribute("data-content-version", "46");
  await expect(page.getByRole("tab", { name: "Данные", exact: true })).toHaveAttribute("aria-selected", "true");
  await expect(page.locator('[data-content-copy="#content-detail-metadata-job-preview-krea"]')).toBeFocused();
  await expect(page.locator(".content-retention")).toHaveAttribute("open", "");
  await expect(page.locator("[data-content-retention] strong").first()).toHaveText("999");
  await page.getByRole("tab", { name: "Результат", exact: true }).click();
  await expect(page.locator("#content-detail-body img")).toHaveAttribute("data-sentinel", "original");
  await page.keyboard.press("Escape");
  await expect(page.locator('[data-content-task-key="job-preview-krea"] .content-gallery-preview')).toBeFocused();
});

test("content new sensitive media does not inherit an old reveal", async ({ page, request }) => {
  const f = await setup(page, request);
  const row = page.locator('[data-content-task-key="job-preview-flux"]');
  await row.locator(".content-gallery-preview").click();
  await expect(row).toHaveClass(/is-revealed/);
  await row.locator(".content-gallery-preview").click();
  await expect(page.locator("#content-detail-body img")).toBeVisible();
  const changed = await page.evaluate(html => {
    const doc = new DOMParser().parseFromString(html, "text/html");
    const card = doc.querySelector('[data-content-task-key="job-preview-flux"]');
    const template = doc.querySelector('[data-content-task-detail-key="job-preview-flux"]');
    card.dataset.contentVersion = template.dataset.contentVersion = "new-media";
    card.dataset.contentMediaSignature = "true:new-media";
    template.content.querySelector(".content-detail").dataset.contentMediaSignature = "true:new-media";
    return doc.documentElement.outerHTML;
  }, f.fixture);
  f.payload(changed); await f.emit();
  await expect(row).not.toHaveClass(/is-revealed/);
  await expect(page.locator("#content-detail-body img")).toBeHidden();
  await expect(page.locator("[data-content-reveal]")).toBeVisible();
  await page.locator("[data-content-reveal]").click();
  await expect(page.locator("#content-detail-body img")).toBeVisible();
});

test("content retains stale data on error, retries and clears private views on access loss", async ({ page, request }, info) => {
  const f = await setup(page, request);
  f.status(503); await page.locator("[data-content-refresh]").click();
  await expect(page.locator("[data-admin-content-page]")).toHaveAttribute("data-content-state", "offline");
  await expect(page.locator("[data-content-task-key]")).toHaveCount(4);
  await expect(page.locator("[data-content-live-label]")).toContainText("Нет связи");
  await page.screenshot({ path: info.outputPath("content-offline.png"), fullPage: true });
  f.status(200); await f.refresh();
  await page.locator('[data-content-task-key="job-preview-krea"] .content-gallery-preview').click();
  f.status(403); await f.emit();
  await expect(page.locator("#content-detail-dialog")).toBeHidden();
  await expect(page.locator("[data-content-private]")).toBeEmpty();
  await expect(page.locator("[data-content-access] a")).toBeFocused();
  const reads = f.reads();
  await page.clock.fastForward(120000); expect(f.reads()).toBe(reads);
  await assertNoViewportOverflow(page, "content access");
});

test("content empty and malformed updates remain distinct", async ({ page, request }, info) => {
  const f = await setup(page, request);
  f.payload("<main>broken</main>"); await page.locator("[data-content-refresh]").click();
  await expect(page.locator("[data-admin-content-page]")).toHaveAttribute("data-content-state", "offline");
  await expect(page.locator("[data-content-task-key]")).toHaveCount(4);
  const empty = await page.evaluate(html => {
    const doc = new DOMParser().parseFromString(html, "text/html");
    const gallery = doc.querySelector("[data-admin-content-gallery]");
    gallery.replaceChildren(); const message = doc.createElement("div"); message.dataset.contentEmpty = ""; message.className = "empty-state"; message.textContent = "Заданий не найдено"; gallery.append(message);
    return doc.documentElement.outerHTML;
  }, f.fixture);
  f.payload(empty); await f.refresh();
  await expect(page.locator("[data-content-empty]")).toBeVisible();
  await expect(page.locator("[data-content-task-key]")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("content-empty.png"), fullPage: true });
});

test("content long values and 320px layout fit the workspace and inspector", async ({ page, request }, info) => {
  test.skip(info.project.name !== "desktop-1440", "extra responsive widths once per browser");
  const f = await setup(page, request);
  const long = await page.evaluate(html => {
    const doc = new DOMParser().parseFromString(html, "text/html");
    doc.querySelector(".content-gallery-model").textContent = "Model_" + "verylongname".repeat(12);
    doc.querySelector(".content-owner-link").textContent = "long_username".repeat(10);
    return doc.documentElement.outerHTML;
  }, f.fixture);
  f.payload(long); await f.refresh();
  for (const width of [320, 640, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await assertNoViewportOverflow(page, "content long " + width);
    await page.screenshot({ path: info.outputPath("content-long-" + width + ".png"), fullPage: true });
    await page.locator('[data-content-task-key="job-preview-krea"] .content-gallery-preview').click();
    await page.getByRole("tab", { name: "Промпт", exact: true }).click();
    const overflow = await page.locator(".content-detail-window").evaluate(node => node.scrollWidth - node.clientWidth);
    expect(overflow).toBeLessThanOrEqual(1);
    await page.keyboard.press("Escape");
  }
});

test("content mixed media, assistant, chat, queue and cancellation retain their meaning", async ({ page, request }, info) => {
  const f = await setup(page, request);
  const mixed = await (await request.get("/preview/content?scenario=mixed")).text();
  f.payload(mixed); await f.refresh();
  await expect(page.locator("[data-content-task-key]")).toHaveCount(9);
  const videoRow = page.locator('[data-content-task-key="video-preview"]');
  await videoRow.locator(".content-gallery-preview").click();
  const video = page.locator("#content-detail-body video");
  await video.evaluate(async node => { node.muted = true; node.loop = true; await node.play(); node.dataset.sentinel = "same-video"; });
  await expect.poll(() => video.evaluate(node => node.currentTime)).toBeGreaterThan(0);
  const updated = await page.evaluate(html => {
    const doc = new DOMParser().parseFromString(html, "text/html");
    doc.querySelector('[data-content-task-key="video-preview"]').dataset.contentVersion = "video-2";
    doc.querySelector('[data-content-task-detail-key="video-preview"]').dataset.contentVersion = "video-2";
    return doc.documentElement.outerHTML;
  }, mixed);
  f.payload(updated); await f.emit();
  await expect(videoRow).toHaveAttribute("data-content-version", "video-2");
  await expect(video).toHaveAttribute("data-sentinel", "same-video");
  await expect.poll(() => video.evaluate(node => node.paused)).toBe(false);
  await page.screenshot({ path: info.outputPath("content-video.png") });
  await page.getByRole("tab", { name: "Промпт", exact: true }).click();
  await expect.poll(() => video.evaluate(node => node.paused)).toBe(true);
  await page.keyboard.press("Escape");
  for (const [key, text] of [["chat-preview", "Общий план, средний план, деталь."], ["assistant-preview", "Уточнённая идея"], ["queued-preview", "Ожидает GPU"], ["cancelled-preview", "Задание было остановлено"]]) {
    await page.locator('[data-content-task-key="' + key + '"] .content-gallery-preview').click();
    await expect(page.locator('[data-content-pane="result"]')).toContainText(text);
    if (key === "assistant-preview") {
      await page.getByRole("tab", { name: "Промпт", exact: true }).click();
      await expect(page.locator('[data-content-pane="prompt"]')).toContainText("Оставлен исходный");
    }
    await page.keyboard.press("Escape");
  }
});

test("content filter form submits existing query fields and preserves empty recovery", async ({ page }) => {
  await page.goto("/preview/content");
  await settlePage(page);
  await page.locator('[name="service"]').selectOption("ollama");
  await page.locator('[name="user"]').fill("missing-user");
  await page.locator('[name="q"]').fill("missing-query");
  await page.getByRole("button", { name: "Найти", exact: true }).click();
  await expect(page).toHaveURL(/\/admin\/content\?/);
  const url = new URL(page.url());
  expect(url.searchParams.get("service")).toBe("ollama");
  expect(url.searchParams.get("user")).toBe("missing-user");
  expect(url.searchParams.get("q")).toBe("missing-query");
  await expect(page.locator('[name="service"]')).toHaveValue("ollama");
  await expect(page.locator("[data-content-empty]")).toBeVisible();
  await expect(page.locator("[data-content-empty] a")).toHaveAttribute("href", "/admin/content");
});
