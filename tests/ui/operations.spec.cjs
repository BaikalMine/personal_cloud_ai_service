const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

async function setup(page, request, scenario = "") {
  await page.clock.install({ time: new Date("2026-09-01T07:14:00Z") });
  const response = await request.get(`/admin/operations/overview?scenario=${scenario}`);
  expect(response.ok()).toBeTruthy();
  const fixture = await response.json();
  let reads = 0, status = 200, payload = fixture, held = false, release;
  const legacy = [];
  page.on("request", request => { if (request.url().includes("/admin/system/overview")) legacy.push(request.url()); });
  await page.route("**/admin/operations/overview", async route => {
    reads++;
    const json = payload, code = status;
    if (held) { held = false; await new Promise(resolve => { release = resolve; }); }
    await route.fulfill({ status: code, json });
  });
  await page.goto(`/preview/admin?scenario=${scenario}`);
  await expect(page.locator("[data-operations-page]")).toHaveAttribute("data-ops-state", "ready");
  await settlePage(page);
  return { fixture, reads: () => reads, legacy, status: value => { status = value; }, payload: value => { payload = value; }, hold: () => { held = true; }, release: () => release?.(), holding: () => !!release };
}

for (const theme of ["light", "dark"]) {
  test(`operations ${theme} hierarchy, chart, keyboard and accessibility`, async ({ page, request }, testInfo) => {
    await page.emulateMedia({ colorScheme: theme });
    const f = await setup(page, request);
    await expect(page.locator("h1")).toHaveText("Операции");
    await expect(page.locator("[data-ops-gpu-kind]")).toHaveCount(4);
    await expect(page.locator("[data-ops-attention] a")).toHaveCount(5);
    expect(f.legacy).toEqual([]);
    const positions = await page.evaluate(() => [".operations-host-now", "[data-ops-attention]", ".operations-gpu-work", "#dependencies", ".operations-host"].map(selector => document.querySelector(selector).getBoundingClientRect().top));
    expect(positions).toEqual([...positions].sort((a,b) => a-b));
    await expect(page.locator('[data-gauge-detail="memory"]')).toHaveText("Доступно 39.0 ГБ");
    await expect(page.locator('[data-gauge-detail="gpu_memory"]')).toHaveText("Свободно 15.0 ГБ");
    await expect(page.locator("[data-system-status]")).toHaveText("Данные устарели");
    await expect(page.locator("[data-system-last-data]")).toContainText("Замер:");
    await expect(page.locator("[data-system-history] svg")).toBeVisible();
    const toggle = page.locator('[data-history-series="cpu"]');
    await toggle.click(); await expect(toggle).toHaveAttribute("aria-pressed", "false");
    await page.locator("[data-ops-refresh]").focus();
    await page.keyboard.press("Enter");
    await expect.poll(f.reads).toBe(2);
    await expect(toggle).toHaveAttribute("aria-pressed", "false");
    await assertNoViewportOverflow(page, `operations ${theme}`);
    const accessibility = await new AxeBuilder({ page }).include("main").analyze();
    expect(accessibility.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({ path: testInfo.outputPath(`resources-${theme}.png`) });
    await page.screenshot({ path: testInfo.outputPath(`operations-${theme}.png`), fullPage: true });
  });
}

test("operations replaces jobs and warnings together, preserves disclosure and focused links", async ({ page, request }) => {
  const f = await setup(page, request);
  const details = page.locator("[data-ops-disclosure]");
  await details.locator("summary").click();
  await details.locator("summary").focus();
  await page.clock.fastForward(10000);
  await expect.poll(f.reads).toBe(2);
  await expect(details).toHaveAttribute("open", "");
  await expect(details.locator("summary")).toBeFocused();
  const link = page.locator('[data-attention-key="dependencies"]');
  await link.focus();
  await page.clock.fastForward(10000);
  await expect(link).toBeFocused();
  const changed = await (await request.get("/admin/operations/overview?scenario=changed")).json();
  f.payload(changed);
  await page.clock.fastForward(10000);
  await expect(page.locator("[data-active-job]")).toHaveCount(1);
  await expect(page.locator(".operations-worker-list [data-worker-key]")).toHaveCount(2);
  await expect(page.locator(".operations-worker-list")).toContainText("Новая ошибка фонового процесса");
  await expect(page.locator("[data-ops-disclosure] [data-worker-key]")).toHaveCount(16);
  const empty = await (await request.get("/admin/operations/overview?scenario=empty")).json();
  f.payload(empty);
  await page.clock.fastForward(10000);
  await expect(page.locator("[data-active-job]")).toHaveCount(0);
  await expect(page.locator("[data-ops-attention] a")).toHaveCount(0);
  await expect(page.locator("[data-ops-refresh]")).toBeFocused();
  await expect(page.locator('[data-gauge-value="gpu"]')).toHaveText("-");
  await expect(page.locator('[data-gauge-value="memory"]')).toHaveText("-");
  await expect(page.locator("#active-jobs")).not.toContainText("готова к следующему запуску");
  await expect(page.locator("#maintenance")).toContainText("Нет данных о фоновых процессах");
});

test("operations history filters samples and generation markers on the same time axis", async ({ page, request }, testInfo) => {
  const f = await setup(page, request);
  const chart = page.locator("[data-system-history]");
  const markers = chart.locator(".system-history-markers line");
  const windowButton = minutes => page.locator(`[data-history-window="${minutes}"]`);
  await expect(markers).toHaveCount(4);
  await windowButton(15).focus();
  await page.keyboard.press("Enter");
  await expect(windowButton(15)).toHaveAttribute("aria-pressed", "true");
  await expect(windowButton(1440)).toHaveAttribute("aria-pressed", "false");
  await expect(markers).toHaveCount(1);
  await expect(page.locator("[data-system-history-caption]")).toHaveText("Замеров: 9 · заданий: 1");
  await expect(chart.locator(".system-history-lines polyline")).toHaveCount(4);
  await expect(chart.locator(".system-history-lines circle")).toHaveCount(8);
  await expect(chart.locator(".system-history-time").first()).toHaveText("09:59");
  await page.clock.fastForward(10000);
  await expect.poll(f.reads).toBeGreaterThan(1);
  await expect(windowButton(15)).toBeFocused();
  await expect(markers).toHaveCount(1);
  await page.locator("#host-history").screenshot({ path: testInfo.outputPath("history-15m.png") });
  await windowButton(60).click();
  await expect(markers).toHaveCount(2);
  await windowButton(360).click();
  await expect(markers).toHaveCount(4);
});

test("operations distinguishes a missing GPU reading from a zero reading", async ({ page, request }) => {
  const f = await setup(page, request);
  f.payload({ ...f.fixture, system: { ...f.fixture.system, host: { ...f.fixture.system.host, cpu_percent: 0, gpu_available: false } } });
  await page.locator("[data-ops-refresh]").click();
  await expect(page.locator('[data-gauge-value="cpu"]')).toHaveText("0%");
  await expect(page.locator('[data-gauge="cpu"]')).toBeVisible();
  await expect(page.locator('[data-gauge-value="gpu"]')).toHaveText("-");
  await expect(page.locator('[data-gauge="gpu"]')).toBeHidden();
  await expect(page.locator('[data-gauge="gpu_memory"]')).toBeHidden();
  await expect(page.locator('[data-gauge-detail="gpu_memory"]')).toHaveText("Нет данных VRAM");
});

test("operations separates device reads, WSL cache and Windows process memory", async ({ page, request }, info) => {
  await setup(page, request);
  const details = page.locator("#host-resources");
  await page.getByRole("link", { name: "Диски и память" }).click();
  await expect(page).toHaveURL(/#host-resources$/);
  await expect(details.locator("[data-windows-resource-age]")).toContainText("устаревший замер");
  await expect(details.locator("[data-host-volumes]")).toContainText("342.0 ГиБ свободно");
  const disks = details.locator("[data-host-disk-reads] > div");
  await expect(disks.nth(0)).toContainText("7.5 МиБ за 30 с");
  await expect(disks.nth(1)).toContainText("0 Б/с");
  await expect(disks.nth(2)).toContainText("Ожидаем два замера");
  await expect(details.locator("[data-host-wsl]")).toContainText("Файловый кэш23.0 ГиБ");
  await expect(details.locator("[data-host-wsl]")).toContainText("Анонимная память процессов1.9 ГиБ");
  await expect(details.locator("[data-host-processes]")).toContainText("18.0 ГиБ в ОЗУ");
  await expect(details.locator("[data-host-processes]")).toContainText("96.0 МиБ частный commit");
  await assertNoViewportOverflow(page, "operations resource diagnostics");
  await details.screenshot({ path: info.outputPath("host-diagnostics.png") });
});

test("operations refreshes GPU ownership without treating uncertainty as free", async ({ page, request }) => {
  const f = await setup(page, request);
  const owner = page.locator("[data-gpu-owner]");
  await expect(owner).toHaveAttribute("data-owner-state", "reserved");
  await expect(owner).toContainText("Harness");
  await expect(owner).toContainText("Держит резерв");
  for (const [scenario, state, label] of [
    ["changed", "running", "ComfyUI"], ["gpu-mining", "running", "Майнер"],
    ["gpu-conflict", "conflict", "Несколько претендентов"], ["empty", "unknown", "Не подтверждён"],
  ]) {
    f.payload(await (await request.get(`/admin/operations/overview?scenario=${scenario}`)).json());
    await page.locator("[data-ops-refresh]").click();
    await expect(owner).toHaveAttribute("data-owner-state", state);
    await expect(owner).toContainText(label);
    if (state === "conflict") {
      await expect(owner).toContainText("Harness · Держит резерв");
      await expect(owner).toContainText("Майнер · Выполняется");
    }
  }
  await expect(owner).toContainText("Это не подтверждение свободной GPU");
  await expect(page.locator("[data-host-volumes]")).toHaveCount(0);
  await expect(page.locator("[data-host-wsl]")).toHaveCount(0);
});

test("operations transient failure keeps data, manual retry and access loss recover explicitly", async ({ page, request }, testInfo) => {
  const f = await setup(page, request);
  const snapshot = await page.locator("[data-ops-snapshot]").textContent();
  f.status(503);
  await page.locator("[data-ops-refresh]").click();
  await expect(page.locator("[data-operations-page]")).toHaveAttribute("data-ops-state", "offline");
  expect(await page.locator("[data-ops-snapshot]").textContent()).toBe(snapshot);
  await expect(page.locator("[data-ops-error]")).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("operations-offline.png"), fullPage: true });
  f.status(200); await page.locator("[data-ops-refresh]").click();
  await expect(page.locator("[data-ops-error]")).toBeHidden();
  f.status(403); await page.locator("[data-ops-refresh]").click();
  await expect(page.locator("[data-ops-login]")).toBeVisible();
  await expect(page.locator("[data-ops-login]")).toBeFocused();
  await expect(page.locator("[data-ops-snapshot]")).toBeEmpty();
  await expect(page.locator(".operations-host-now")).toBeHidden();
  await expect(page.locator(".operations-host-now")).toBeEmpty();
  await expect(page.locator(".operations-host")).toBeHidden();
  const reads = f.reads(); await page.clock.fastForward(180000); expect(f.reads()).toBe(reads);
  await assertNoViewportOverflow(page, "operations access loss");
});

test("operations coalesces concurrent refreshes and discards pagehide responses", async ({ page, request }) => {
  const f = await setup(page, request);
  f.hold(); await page.locator("[data-ops-refresh]").click();
  await expect.poll(f.holding).toBeTruthy();
  await page.evaluate(() => { for (let i = 0; i < 20; i++) document.dispatchEvent(new Event("visibilitychange")); });
  await page.clock.fastForward(20000); expect(f.reads()).toBe(2);
  await page.locator("[data-ops-snapshot]").evaluate(node => { node.dataset.sentinel = "original"; });
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide")));
  f.release();
  await page.clock.fastForward(60000);
  await expect(page.locator("[data-ops-snapshot]")).toHaveAttribute("data-sentinel", "original");
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })));
  await expect.poll(f.reads).toBe(3);
  await expect(page.locator("[data-ops-snapshot]")).not.toHaveAttribute("data-sentinel", "original");
});

test("operations rejects malformed snapshots without replacing valid content", async ({ page, request }) => {
  const f = await setup(page, request);
  f.payload({ ...f.fixture, snapshot_html: '<div data-ops-snapshot><script>window.bad=true</script></div>' });
  await page.locator("[data-ops-refresh]").click();
  await expect(page.locator("[data-operations-page]")).toHaveAttribute("data-ops-state", "offline");
  await expect(page.locator("[data-active-job]")).toHaveCount(2);
  expect(await page.evaluate(() => window.bad)).toBeUndefined();
});

test("operations long names remain readable", async ({ page, request }, testInfo) => {
  await setup(page, request, "long");
  await assertNoViewportOverflow(page, "operations long names");
  await page.locator("#active-jobs").screenshot({ path: testInfo.outputPath("operations-long-jobs.png") });
});

test("operations extra narrow and zoom-equivalent layouts", async ({ page, request }, testInfo) => {
  test.skip(testInfo.project.name !== "desktop-1440", "extra widths run once");
  await setup(page, request, "long");
  for (const width of [320, 640, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await assertNoViewportOverflow(page, `operations ${width}`);
    await page.screenshot({ path: testInfo.outputPath(`operations-${width}.png`), fullPage: true });
  }
});

test("operations remains useful without JavaScript", async ({ browser }, testInfo) => {
  const context = await browser.newContext({ javaScriptEnabled: false, baseURL: testInfo.project.use.baseURL, viewport: testInfo.project.use.viewport });
  const page = await context.newPage();
  try {
    await page.goto("/preview/admin");
    await expect(page.locator("[data-ops-gpu-kind]")).toHaveCount(4);
    await expect(page.locator("[data-active-job]")).toHaveCount(2);
    await expect(page.locator("[data-ops-controls]")).toBeHidden();
    await page.locator("[data-ops-disclosure] summary").click();
    await expect(page.locator("[data-ops-disclosure]")).toHaveAttribute("open", "");
    await assertNoViewportOverflow(page, "operations without JS");
  } finally { await context.close(); }
});
