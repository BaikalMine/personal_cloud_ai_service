const { test, expect } = require("@playwright/test");
const { assertNoViewportOverflow } = require("./helpers.cjs");

async function liveFixture(page) {
  await page.clock.install({ time: new Date("2026-09-01T07:14:00Z") });
  await page.addInitScript(() => {
    window.liveStreams = [];
    Math.random = () => 0.5;
    window.EventSource = class extends EventTarget {
      constructor(url) { super(); this.url = String(url); this.closed = false; window.liveStreams.push(this); }
      close() { this.closed = true; }
    };
    window.liveEmit = (path, name, data = "0", old = false) => {
      const candidates = window.liveStreams.filter(stream => stream.url.startsWith(path) && (old || !stream.closed));
      const stream = old ? candidates[0] : candidates.at(-1);
      stream?.dispatchEvent(name === "error" ? new Event("error") : new MessageEvent(name, { data }));
    };
    let hidden = false;
    Object.defineProperty(document, "hidden", { configurable: true, get: () => hidden });
    window.liveHidden = value => { hidden = value; document.dispatchEvent(new Event("visibilitychange")); };
  });
}

test("generation coalesces bursts and reconnects from applied data, including a lower revision", async ({ page }, testInfo) => {
  await liveFixture(page);
  let revision = 100;
  let reads = 0;
  let hold = false;
  let release;
  await page.route("**/generate/jobs", async route => {
    reads++;
    const response = await route.fetch();
    const json = await response.json();
    json.revision = revision;
    if (hold) { hold = false; await new Promise(done => { release = done; }); }
    await route.fulfill({ response, json });
  });
  await page.goto("/preview/generate");
  await page.waitForFunction(() => window.liveStreams.some(stream => stream.url === "/generate/jobs/events?since=100"));
  const before = reads;
  revision = 101; hold = true;
  await page.evaluate(() => { for (let i = 0; i < 20; i++) window.liveEmit("/generate/jobs/events", "jobs", "101"); });
  await expect.poll(() => Boolean(release)).toBe(true);
  revision = 102; release();
  await expect.poll(() => reads).toBe(before + 1);
  await page.clock.fastForward(200);
  await expect.poll(() => reads).toBe(before + 2);
  await page.evaluate(() => window.liveEmit("/generate/jobs/events", "error"));
  await page.clock.fastForward(2000);
  await page.waitForFunction(() => window.liveStreams.some(stream => !stream.closed && stream.url === "/generate/jobs/events?since=102"));
  const after = reads;
  revision = 4;
  await page.evaluate(() => window.liveEmit("/generate/jobs/events", "ready", "102"));
  await expect.poll(() => reads).toBeGreaterThan(after);
  await page.evaluate(() => window.liveEmit("/generate/jobs/events", "error"));
  await page.clock.fastForward(2000);
  await page.waitForFunction(() => window.liveStreams.some(stream => !stream.closed && stream.url === "/generate/jobs/events?since=4"));
  await assertNoViewportOverflow(page, "reconnected generation");
  await page.screenshot({ path: testInfo.outputPath("live-generation.png") });
});

test("hidden generation slows optional polls while notifications remain available", async ({ page }) => {
  await liveFixture(page);
  let queueReads = 0;
  let jobReads = 0;
  await page.route("**/generate/queue", async route => { queueReads++; await route.continue(); });
  await page.route("**/generate/jobs", async route => { jobReads++; await route.continue(); });
  await page.goto("/preview/generate");
  await page.waitForFunction(() => window.liveStreams.some(stream => stream.url.startsWith("/generate/jobs/events")) && window.liveStreams.some(stream => stream.url.startsWith("/notifications/events")));
  await page.evaluate(() => window.liveHidden(true));
  const beforeQueue = queueReads, beforeJobs = jobReads;
  await page.clock.fastForward(20000);
  expect(queueReads).toBe(beforeQueue); expect(jobReads).toBe(beforeJobs);
  expect(await page.evaluate(() => window.liveStreams.filter(stream => !stream.closed && stream.url.startsWith("/generate/jobs/events")).length)).toBe(0);
  expect(await page.evaluate(() => window.liveStreams.filter(stream => !stream.closed && stream.url.startsWith("/notifications/events")).length)).toBe(1);
  await page.clock.fastForward(10000);
  await expect.poll(() => queueReads).toBe(beforeQueue + 1);
  await page.evaluate(() => window.liveHidden(false));
  await expect.poll(() => jobReads).toBeGreaterThan(beforeJobs);
  await page.waitForFunction(() => window.liveStreams.filter(stream => !stream.closed && stream.url.startsWith("/generate/jobs/events")).length === 1);
});

test("notifications reconcile ready and stop reconnecting after session loss", async ({ page }) => {
  await liveFixture(page);
  let reads = 0;
  let expired = false;
  await page.route("**/notifications?*", async route => {
    reads++;
    if (expired) await route.fulfill({ status: 401, json: { error: "expired" } });
    else await route.fulfill({ json: { notifications: [], summary: { revision: 5 }, preferences: { in_app_enabled: true } } });
  });
  await page.goto("/preview/tasks");
  await page.waitForFunction(() => window.liveStreams.some(stream => stream.url === "/notifications/events?since=5"));
  const before = reads;
  await page.evaluate(() => window.liveEmit("/notifications/events", "ready", '{"revision":5}'));
  await expect.poll(() => reads).toBe(before + 1);
  expired = true;
  await page.evaluate(() => window.liveEmit("/notifications/events", "error"));
  await expect(page.locator("[data-notification-list]")).toContainText("Войдите в аккаунт снова");
  const closedReads = reads;
  await page.clock.fastForward(180000);
  expect(reads).toBe(closedReads);
  expect(await page.evaluate(() => window.liveStreams.filter(stream => !stream.closed && stream.url.startsWith("/notifications/events")).length)).toBe(0);
});

test("content drops hidden reads and preserves unchanged cards through reconnect", async ({ page }, testInfo) => {
  await liveFixture(page);
  let reads = 0;
  await page.route("**/preview/content?live=1", async route => { reads++; await route.continue(); });
  await page.goto("/preview/content");
  await expect(page.locator("[data-admin-content-page]")).toHaveAttribute("data-content-state", "ready");
  await page.waitForFunction(() => window.liveStreams.some(stream => stream.url.startsWith("/admin/content/events")));
  const card = page.locator("[data-content-task-key]").first();
  await card.evaluate(node => { node.dataset.sentinel = "kept"; });
  await page.evaluate(() => window.liveEmit("/admin/content/events", "ready", "45"));
  await expect.poll(() => reads).toBe(2);
  await expect(card).toHaveAttribute("data-sentinel", "kept");
  await page.evaluate(() => window.liveHidden(true));
  await page.clock.fastForward(180000);
  expect(reads).toBe(2);
  await page.evaluate(() => window.liveHidden(false));
  await expect.poll(() => reads).toBe(3);
  await expect(card).toHaveAttribute("data-sentinel", "kept");
  await assertNoViewportOverflow(page, "reconnected content");
  await page.screenshot({ path: testInfo.outputPath("live-content.png") });
});

test("system overview slows hidden reads and stops after access loss", async ({ page }) => {
  await liveFixture(page);
  let reads = 0;
  let expired = false;
  await page.route("**/admin/operations/overview", async route => {
    reads++;
    if (expired) await route.fulfill({ status: 403, json: { error: "forbidden" } });
    else await route.fulfill({ response: await route.fetch() });
  });
  await page.goto("/preview/admin");
  await expect.poll(() => reads).toBe(1);
  await page.evaluate(() => window.liveHidden(true));
  await page.clock.fastForward(50000);
  expect(reads).toBe(1);
  await page.clock.fastForward(10000);
  await expect.poll(() => reads).toBe(2);
  expired = true;
  await page.evaluate(() => window.liveHidden(false));
  await expect.poll(() => reads).toBe(3);
  await page.clock.fastForward(180000);
  expect(reads).toBe(3);
});
