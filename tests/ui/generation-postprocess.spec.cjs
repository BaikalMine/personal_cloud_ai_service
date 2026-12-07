const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { settlePage, assertNoViewportOverflow, expectFocusInside } = require("./helpers.cjs");
const prefix = "/generate/postprocess/", child = "postprocess-browser-child-0001";
const panel = page => page.locator("#generation-postprocess");
const card = page => page.locator('[data-gallery-item][data-job-id="gallery-preview-job-000"]');
const body = route => new URLSearchParams(route.request().postData());
const measured = { width: 1280, height: 832, frames: 1 };
const choices = v => ({ version: 1, checked_at: new Date().toISOString(), source: { job_id: v.get("source_job_id"), media_id: v.get("source_media_id"), measurement: measured },
  upscale: [{ options: { width: 1600, height: 1040, interpolate: 1, rtx_quality: "HIGH" } }, { options: { width: 2560, height: 1664, interpolate: 1, rtx_quality: "HIGH" } }, { options: { width: 2560, height: 1664, interpolate: 1, rtx_quality: "ULTRA" } }],
  interpolation: [], color: [{ options: { width: 1280, height: 832, interpolate: 1, color_method: "adain", color_strength: .7 } }, { options: { width: 1280, height: 832, interpolate: 1, color_method: "mean_std", color_strength: .7 } }], reasons: { interpolation: "Только для видео" } });
function quote(v) {
  const options = Object.fromEntries(["width", "height", "interpolate", "color_strength"].filter(key => v.has(key)).map(key => [key, Number(v.get(key))]));
  for (const key of ["rtx_quality", "rife_checkpoint", "color_method"]) if (v.has(key)) options[key] = v.get(key);
  const sources = [{ job_id: v.get("source_job_id"), media_id: v.get("source_media_id"), ...measured }];
  if (v.has("reference_media_id")) sources.push({ job_id: v.get("reference_job_id"), media_id: v.get("reference_media_id"), ...measured });
  return { request_id: v.get("request_id"), state: "quoted", accepted: false, confirmation: "a".repeat(64), expires_at: new Date(Date.now() + 300000).toISOString(), sources, plan: { version: 1, media_type: "image", options }, cost: 1 };
}
const accepted = v => ({ request_id: v.get("request_id"), state: "accepted", accepted: true, job_id: child, publication_pending: false });
async function open(page, menu = false) {
  await page.goto("/preview/gallery"); await settlePage(page);
  if (menu) { await card(page).locator(".gallery-card-menu summary").click(); await card(page).locator("[data-gallery-postprocess]").click(); }
  else { await card(page).locator("[data-gallery-open]").click(); await page.locator("[data-viewer-postprocess]").click(); }
  await expect(panel(page)).toBeVisible(); await expect(panel(page)).toHaveAttribute("data-phase", "editing");
}
test.beforeEach(async ({ page }) => {
  page.on("pageerror", err => { throw err; });
  await page.route(`**${prefix}options`, route => route.fulfill({ json: choices(body(route)) }));
  await page.route(`**${prefix}quote`, route => route.fulfill({ json: quote(body(route)) }));
  await page.route(`**${prefix}confirm`, route => route.fulfill({ json: accepted(body(route)) }));
  await page.route(`**${prefix}discard`, route => route.fulfill({ json: { request_id: body(route).get("request_id"), state: "cancelled", accepted: false } }));
});
test("exact source, separate quote and consent, full image and keyboard", async ({ page }, info) => {
  const writes = []; page.on("request", request => { if (request.method() === "POST") writes.push(request); });
  await open(page); const p = panel(page);
  await expect(p.locator("[data-pp-calculate]")).toBeDisabled();
  await expect(p.locator("[data-pp-motion]")).toBeDisabled();
  await expect.poll(() => p.locator("[data-pp-media] img").evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
  await expect(p.locator("[data-pp-media] img")).toHaveCSS("object-fit", "contain");
  await p.locator("[data-pp-size]").selectOption("2560x1664");
  await expect(p.locator("[data-pp-quality]")).toHaveValue("HIGH");
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme }); await assertNoViewportOverflow(page, `postprocess editing ${theme}`);
    const footer = await p.locator("footer").boundingBox(); expect(footer.y + footer.height).toBeLessThanOrEqual(page.viewportSize().height);
    await page.screenshot({ path: info.outputPath(`editing-${theme}.png`) });
  }
  expect((await new AxeBuilder({ page }).include("#generation-postprocess").analyze()).violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
  await p.locator("[data-pp-calculate]").click(); await expect(p).toHaveAttribute("data-phase", "quoted");
  await expect(p.locator("[data-pp-facts]")).toContainText("2560 × 1664"); await expect(p.locator("[data-pp-cost]")).toContainText("1 изображение");
  expect(writes.filter(r => r.url().endsWith("/confirm"))).toHaveLength(0);
  const quoteBody = new URLSearchParams(writes.find(r => r.url().endsWith("/quote")).postData());
  expect(quoteBody.get("source_job_id")).toBe("gallery-preview-job-000"); expect(quoteBody.get("source_media_id")).toBe("1"); expect(quoteBody.has("seed")).toBe(false);
  await page.screenshot({ path: info.outputPath("quote.png") });
  for (let n = 0; n < 10; n++) { await page.keyboard.press("Tab"); await expectFocusInside(page, "#generation-postprocess"); }
  await p.locator("[data-pp-confirm]").click(); await expect(p).toHaveAttribute("data-phase", "accepted");
  await expect(p.locator("[data-pp-task]")).toHaveAttribute("href", /task=generation%3Apostprocess-browser-child-0001/);
  expect(writes.filter(r => r.url().endsWith("/confirm"))).toHaveLength(1);
  expect(writes.some(r => /\/generate\/run|\/prompt$/.test(r.url()))).toBe(false);
  await page.keyboard.press("Escape"); await expect(p).not.toBeVisible(); await expect(card(page).locator("[data-gallery-open]")).toBeFocused();
  await expect(p.locator("img,video")).toHaveCount(0);
});
test("reference search keeps exact IDs, no thumbnail fanout, explicit sensitive reveal", async ({ page }, info) => {
  const referenceID = "9007199254741001", secondID = "9007199254741000", loads = [], queries = [];
  page.on("request", r => { if (r.url().includes("pp-reference=")) loads.push(r.url()); });
  await page.route(`**${prefix}references?*`, route => {
    const query = new URL(route.request().url()).searchParams; queries.push(query);
    const second = query.has("before");
    return route.fulfill({ json: { items: [{ media_id: second ? secondID : referenceID, job_id: "color-reference-job-0001", filename: second ? "second.png" : "очень_длинное_имя_".repeat(20) + ".png", sensitive: true,
      url: `/preview/studio-result.jpg?pp-reference=${second ? secondID : referenceID}`, expires_at: new Date(Date.now() + 60000).toISOString() }], next: second ? "" : referenceID } });
  });
  await open(page, true); const p = panel(page);
  await p.locator("[data-pp-color]").check(); await expect(p.locator("[data-pp-reference] option")).toHaveCount(2);
  expect(loads).toHaveLength(0); await p.locator("[data-pp-reference]").selectOption(referenceID);
  await expect(p.locator("[data-pp-reference-preview]")).toContainText("Показать файл 18+"); expect(loads).toHaveLength(0);
  await p.locator("[data-pp-reference-preview] button").click(); await expect.poll(() => loads.length).toBe(1);
  await p.locator("[data-pp-reference-more]").click(); await expect(p.locator("[data-pp-reference] option")).toHaveCount(3); expect(queries[1].get("before")).toBe(referenceID);
  await expect(p.locator("[data-pp-reference]")).toHaveValue(referenceID); expect(loads.some(url => url.includes(secondID))).toBe(false);
  await p.locator("[data-pp-strength]").fill("45");
  await assertNoViewportOverflow(page, "long reference"); await page.screenshot({ path: info.outputPath("reference.png") });
  let sent; await page.route(`**${prefix}quote`, route => { sent = body(route); return route.fulfill({ json: quote(sent) }); });
  await p.locator("[data-pp-calculate]").click(); await expect(p).toHaveAttribute("data-phase", "quoted");
  expect(sent.get("reference_media_id")).toBe(referenceID); expect(sent.get("color_strength")).toBe("0.45");
  expect(sent.get("width")).toBe("1280"); expect(sent.has("rtx_quality")).toBe(false);
});
test("lost quote reload recovers same request and 404 cannot enable another", async ({ page }) => {
  let sent, recovered, quotes = 0;
  await page.route(`**${prefix}quote`, route => { quotes++; sent = body(route); return route.abort(); });
  await page.route(`**${prefix}status?*`, route => { recovered = new URL(route.request().url()).searchParams.get("request_id"); return route.fulfill({ status: 404, json: { error: "not found" } }); });
  await open(page); await panel(page).locator("[data-pp-size]").selectOption("1600x1040"); await panel(page).locator("[data-pp-calculate]").click();
  await expect(panel(page)).toHaveAttribute("data-phase", "uncertain"); await page.reload(); await settlePage(page);
  await expect(panel(page)).toHaveAttribute("data-phase", "uncertain"); expect(recovered).toBe(sent.get("request_id")); expect(quotes).toBe(1);
  await expect(panel(page).locator("[data-pp-filename]")).toContainText("portrait-a");
  await expect(panel(page).locator("[data-pp-calculate]")).toBeHidden(); await expect(panel(page)).toContainText("ещё может завершиться");
  await page.route(`**${prefix}status?*`, route => route.fulfill({ json: quote(sent) }));
  await panel(page).locator("[data-pp-recover]").click(); await expect(panel(page)).toHaveAttribute("data-phase", "quoted");
  await panel(page).locator("[data-pp-confirm]").click(); await expect(panel(page)).toHaveAttribute("data-phase", "accepted"); expect(quotes).toBe(1);
});
test("lost consent recovers receipt with pending publication and no second POST", async ({ page }) => {
  let sent, confirms = 0;
  await page.route(`**${prefix}confirm`, route => { confirms++; sent = body(route); return route.abort(); });
  await page.route(`**${prefix}status?*`, route => route.fulfill({ json: { ...accepted(sent), publication_pending: true } }));
  await open(page); await panel(page).locator("[data-pp-size]").selectOption("1600x1040"); await panel(page).locator("[data-pp-calculate]").click();
  await panel(page).locator("[data-pp-confirm]").click(); await expect(panel(page)).toHaveAttribute("data-phase", "uncertain");
  await page.reload(); await settlePage(page); await expect(panel(page)).toHaveAttribute("data-phase", "accepted");
  await expect(panel(page)).toContainText("продолжится автоматически"); expect(confirms).toBe(1);
});
test("editing requires discard fence and is safe when confirmation won the race", async ({ page }) => {
  let discarded;
  await page.route(`**${prefix}discard`, route => { discarded = body(route); return route.fulfill({ json: accepted(discarded) }); });
  await open(page); await panel(page).locator("[data-pp-size]").selectOption("1600x1040"); await panel(page).locator("[data-pp-calculate]").click();
  await panel(page).locator("[data-pp-discard]").click(); await expect(panel(page)).toHaveAttribute("data-phase", "accepted"); expect(discarded.get("request_id")).toBeTruthy();
  await expect(panel(page).locator("[data-pp-calculate]")).toBeHidden();
});
test("320px error and unavailable operations retain reachable recovery actions", async ({ page }, info) => {
  await page.setViewportSize({ width: 320, height: 568 });
  await page.route(`**${prefix}options`, route => { const data = choices(body(route)); data.upscale = []; data.color = []; data.reasons = { upscale: "Нет совместимого увеличения", color: "Перенос цвета недоступен", interpolation: "Только для видео" }; return route.fulfill({ json: data }); });
  await open(page); await expect(panel(page).locator("[data-pp-calculate]")).toBeDisabled();
  await assertNoViewportOverflow(page, "320 unavailable"); await page.screenshot({ path: info.outputPath("320-unavailable.png") });
  await page.keyboard.press("Escape");
  await page.route(`**${prefix}options`, route => route.fulfill({ status: 503, json: { error: "Проверка временно недоступна. Повторите позже." } }));
  await card(page).locator(".gallery-card-menu summary").click(); await card(page).locator("[data-gallery-postprocess]").click();
  await expect(panel(page)).toHaveAttribute("data-phase", "error"); await expect(panel(page).locator("[data-pp-reload]")).toBeVisible();
  const action = await panel(page).locator("[data-pp-reload]").boundingBox(); expect(action.y + action.height).toBeLessThanOrEqual(568);
  await assertNoViewportOverflow(page, "320 recovery"); await page.screenshot({ path: info.outputPath("320-error.png") });
});

test("video interpolation carries its required exact resize and rational FPS", async ({ page }, info) => {
  const video = { width: 1280, height: 721, frames: 25, fps_numerator: 30000, fps_denominator: 1001 };
  await page.route(`**${prefix}options`, route => {
    const data = choices(body(route)); data.source.measurement = video;
    data.upscale = [{ options: { width: 1280, height: 728, interpolate: 1, rtx_quality: "HIGH" } }];
    data.interpolation = [{ options: { width: 1280, height: 728, interpolate: 2, rife_checkpoint: "rife49.pth", rtx_quality: "HIGH" }, requires_upscale: true }];
    data.color = []; return route.fulfill({ json: data });
  });
  let sent;
  await page.route(`**${prefix}quote`, route => {
    sent = body(route); const data = quote(sent); data.sources[0] = { ...data.sources[0], ...video }; data.plan.media_type = "video";
    data.plan.fps_numerator = 60000; data.plan.fps_denominator = 1001; return route.fulfill({ json: data });
  });
  await page.goto("/preview/gallery"); await settlePage(page);
  const videoCard = page.locator('[data-gallery-item][data-job-id="gallery-preview-job-004"]');
  await videoCard.locator(".gallery-card-menu summary").click(); await videoCard.locator("[data-gallery-postprocess]").click();
  const p = panel(page); await expect(p).toHaveAttribute("data-phase", "editing");
  await p.locator("[data-pp-motion]").selectOption("0"); await expect(p.locator("[data-pp-size]")).toHaveValue("1280x728");
  await expect.poll(() => p.locator("video").evaluate(video => video.readyState >= 2)).toBe(true);
  await assertNoViewportOverflow(page, "video choices"); await page.screenshot({ path: info.outputPath("video-editing.png") });
  await p.locator("[data-pp-calculate]").click(); await expect(p).toHaveAttribute("data-phase", "quoted");
  expect(sent.get("rife_checkpoint")).toBe("rife49.pth"); expect(sent.get("height")).toBe("728"); expect(sent.get("interpolate")).toBe("2");
  await expect(p.locator("[data-pp-facts]")).toContainText("59,94 FPS"); await expect(p.locator("[data-pp-cost]")).toContainText("1 видео");
  await page.keyboard.press("Escape"); await expect(p.locator("video")).toHaveCount(0); await expect(videoCard.locator(".gallery-card-menu summary")).toBeFocused();
});

test("failed recovery storage prevents quote POST", async ({ page }) => {
  let quotes = 0; await page.route(`**${prefix}quote`, route => { quotes++; return route.abort(); });
  await page.addInitScript(() => {
    const save = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key, value) { if (key.startsWith("gateway.generation-postprocess.pending.")) throw new Error("storage disabled"); return save.call(this, key, value); };
  });
  await open(page); await panel(page).locator("[data-pp-size]").selectOption("1600x1040"); await panel(page).locator("[data-pp-calculate]").click();
  await expect(panel(page)).toHaveAttribute("data-phase", "storage_error"); expect(quotes).toBe(0);
  await expect(panel(page).locator("[data-pp-confirm]")).toBeHidden(); await expect(panel(page).locator("[data-pp-close]")).toBeEnabled();
});

test("closing a pending capability read rejects its late result on a new source", async ({ page }) => {
  let release, started = false;
  const gate = new Promise(resolve => { release = resolve; });
  await page.route(`**${prefix}options`, async route => {
    const values = body(route); if (values.get("source_media_id") === "1") { started = true; await gate; }
    await route.fulfill({ json: choices(values) }).catch(() => {});
  });
  await page.goto("/preview/gallery"); await settlePage(page);
  await card(page).locator(".gallery-card-menu summary").click(); await card(page).locator("[data-gallery-postprocess]").click();
  await expect.poll(() => started).toBe(true); await panel(page).locator("[data-pp-close]").click();
  const next = page.locator('[data-gallery-item][data-job-id="gallery-preview-job-001"]');
  await next.locator(".gallery-card-menu summary").click(); await next.locator("[data-gallery-postprocess]").click();
  await expect(panel(page)).toHaveAttribute("data-phase", "editing"); release();
  await expect(panel(page).locator("[data-pp-filename]")).toContainText("portrait-b");
  let sent; await page.route(`**${prefix}quote`, route => { sent = body(route); return route.fulfill({ json: quote(sent) }); });
  await panel(page).locator("[data-pp-size]").selectOption("1600x1040"); await panel(page).locator("[data-pp-calculate]").click();
  await expect(panel(page)).toHaveAttribute("data-phase", "quoted"); expect(sent.get("source_media_id")).toBe("2");
});

test("expired quote can only be fenced or recovered, never confirmed", async ({ page }) => {
  let sends = 0;
  await page.route(`**${prefix}quote`, route => { const data = quote(body(route)); data.expires_at = new Date(Date.now() - 1000).toISOString(); return route.fulfill({ json: data }); });
  await page.route(`**${prefix}confirm`, route => { sends++; return route.abort(); });
  await open(page); await panel(page).locator("[data-pp-size]").selectOption("1600x1040"); await panel(page).locator("[data-pp-calculate]").click();
  await expect(panel(page)).toHaveAttribute("data-phase", "expired"); await expect(panel(page).locator("[data-pp-confirm]")).toBeHidden();
  await panel(page).locator("[data-pp-discard]").click(); await expect(panel(page)).toHaveAttribute("data-phase", "editing"); expect(sends).toBe(0);
});

test("bundled preview calculates from the actual fixture but cannot execute", async ({ page }) => {
  for (const endpoint of ["options", "quote", "confirm", "discard"]) await page.unroute(`**${prefix}${endpoint}`);
  await open(page); const p = panel(page);
  await expect(p.locator("[data-pp-measured]")).toContainText("Измерено:");
  await p.locator("[data-pp-size]").selectOption({ index: 1 }); await p.locator("[data-pp-calculate]").click();
  await expect(p).toHaveAttribute("data-phase", "quoted"); await p.locator("[data-pp-confirm]").click();
  await expect(p).toHaveAttribute("data-phase", "uncertain"); await expect(p).toContainText("Запуск в предпросмотре отключён");
  await p.locator("[data-pp-discard]").click(); await expect(p).toHaveAttribute("data-phase", "editing");
});

test("viewer action row keeps every command inside 320px", async ({ page }, info) => {
  await page.setViewportSize({ width: 320, height: 568 }); await page.goto("/preview/gallery"); await settlePage(page);
  await card(page).locator("[data-gallery-open]").click(); const viewer = page.locator("#gallery-lightbox");
  await expect(viewer).toBeVisible();
  for (const button of await viewer.locator(".gallery-viewer-actions > :visible").all()) {
    const box = await button.boundingBox(); expect(box.x).toBeGreaterThanOrEqual(0); expect(box.x + box.width).toBeLessThanOrEqual(320); expect(box.y + box.height).toBeLessThanOrEqual(568);
  }
  await assertNoViewportOverflow(page, "320 viewer actions"); await page.screenshot({ path: info.outputPath("320-viewer-actions.png") });
  await viewer.locator("[data-viewer-postprocess]").click(); await expect(panel(page)).toHaveAttribute("data-phase", "editing");
});
