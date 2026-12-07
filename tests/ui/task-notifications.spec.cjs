const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");

const items = [
  { id: 701, source_kind: "lora_training", source_id: "task-training-completed", kind: "lora_training_completed", title: "Обучение LoRA завершено", message: "Коллекция керамики. Откройте задачу, чтобы скачать LoRA.", href: "/tasks?task=lora_training:task-training-completed", read: false, created_at: "2026-09-01T07:00:00Z" },
  { id: 702, source_kind: "lora_caption_series", source_id: "task-caption-series-preview", kind: "lora_caption_series_failed", title: "Не все описания готовы", message: "Готово: 1 из 3. Ошибки: 1. Отменено: 1. Недоступно: 0.", href: "/tasks?task=lora_caption_series:task-caption-series-preview", read: false, created_at: "2026-09-01T07:05:00Z" },
];
const payload = (notifications = items, browser = false) => ({ notifications, summary: { revision: 73, active_count: 4, unread_count: notifications.length }, preferences: { in_app_enabled: true, success_enabled: true, browser_enabled: browser } });

test("training and series notices open the matching task", async ({ page }, testInfo) => {
  await page.route("**/notifications?*", route => route.fulfill({ json: payload() }));
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.goto("/preview/tasks");
    await page.locator(".notification-trigger").click();
    await expect(page.locator(".notification-item")).toHaveCount(2);
    await expect(page.locator(".notification-item.is-failed")).toHaveCount(1);
    await assertNoViewportOverflow(page, `${theme} source notices`);
    await page.screenshot({ path: testInfo.outputPath(`task-notices-${theme}.png`) });
    await page.locator('.notification-item[href*="lora_caption_series:"]').click();
    await expect(page.locator("[data-task-detail-kind]")).toHaveText("Серия описаний");
    await expect(page.locator("[data-task-detail-body]")).toContainText("1 готово из 3");
    await expect(page.locator("[data-task-detail-body]")).toContainText("Эта попытка больше не доступна.");
    await assertNoViewportOverflow(page, `${theme} series inspector`);
    await page.screenshot({ path: testInfo.outputPath(`caption-series-${theme}.png`) });
    const audit = await new AxeBuilder({ page }).analyze();
    expect(audit.violations.filter(item => ["serious", "critical"].includes(item.impact))).toEqual([]);
    await page.getByRole("button", { name: "Кадр 2 · Ошибка", exact: true }).click();
    await expect(page.getByRole("button", { name: "Повторить описание", exact: true })).toBeVisible();
    await page.locator("[data-task-close]").click();
    await page.locator(".notification-trigger").click();
    await page.locator('.notification-item[href*="lora_training:"]').click();
    await expect(page.locator("[data-task-detail-title]")).toHaveText("Коллекция керамики");
    await expect(page.getByRole("link", { name: "Скачать LoRA", exact: true })).toBeVisible();
    await page.locator("[data-task-close]").click();
  }
});

test("browser notification IDs deduplicate reconnect and two tabs", async ({ context, page }) => {
  let current = [];
  await context.addInitScript(() => {
    window.noticeStreams = [];
    window.browserNotices = [];
    window.EventSource = class extends EventTarget {
      constructor(url) { super(); this.url = url; window.noticeStreams.push(this); }
      close() { this.closed = true; }
    };
    window.Notification = class {
      static permission = "granted";
      constructor(title, options) { window.browserNotices.push({ title, ...options }); }
      addEventListener() {}
    };
  });
  await context.route("**/notifications?*", route => route.fulfill({ json: payload(current, true) }));
  const second = await context.newPage();
  for (const tab of [page, second]) {
    await tab.goto("/preview/tasks");
    await tab.waitForFunction(() => window.noticeStreams.some(stream => stream.url.startsWith("/notifications/events")));
    expect(await tab.evaluate(() => Boolean(navigator.locks?.request))).toBe(true);
  }
  const notify = tab => tab.evaluate(() => window.noticeStreams.filter(stream => !stream.closed && stream.url.startsWith("/notifications/events")).forEach(stream => stream.dispatchEvent(new MessageEvent("notifications", { data: '{"revision":74}' }))));
  current = items;
  await Promise.all([notify(page), notify(second)]);
  const shown = async () => [...await page.evaluate(() => window.browserNotices), ...await second.evaluate(() => window.browserNotices)];
  await expect.poll(async () => (await shown()).length).toBe(2);
  expect(new Set((await shown()).map(item => item.tag)).size).toBe(2);
  current = [];
  await notify(page);
  await expect(page.locator("[data-notification-unread-count]")).toHaveText("0");
  current = items;
  await Promise.all([notify(page), notify(second)]);
  await expect(page.locator("[data-notification-unread-count]")).toHaveText("2");
  expect((await shown()).length).toBe(2);
  await second.close();
});

test("expired session clears notices and stops the stream", async ({ page }) => {
  let expired = false;
  await page.route("**/notifications?*", route => route.fulfill(expired ? { status: 401, json: { error: "login_required" } } : { json: payload() }));
  await page.goto("/preview/tasks");
  await page.locator(".notification-trigger").click();
  await expect(page.locator(".notification-item")).toHaveCount(2);
  await page.locator("[data-notification-close]").click();
  expired = true;
  await page.locator(".notification-trigger").click();
  await expect(page.locator(".notification-item")).toHaveCount(0);
  await expect(page.locator("[data-notification-list]")).toContainText("Войдите в аккаунт снова");
  await expect(page.locator("[data-notification-unread-count]")).toHaveText("0");
});

test("reconnecting loads the failure notice without opening the panel", async ({ page }) => {
  let current = [], reads = 0;
  await page.route("**/notifications?*", route => {
    reads++;
    return route.fulfill({ json: payload(current) });
  });
  await page.goto("/preview/tasks");
  await expect.poll(() => reads).toBeGreaterThan(0);
  await expect(page.locator("[data-notification-unread-count]")).toHaveText("0");
  current = [{ id: 703, kind: "generation_failed", read: false, title: "Генерация завершилась с ошибкой",
    message: "ComfyUI прервал генерацию на этапе сэмплирования.", href: "/tasks?task=generation%3Ajob-1" }];
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await expect(page.locator("[data-notification-unread-count]")).toHaveText("1");
  await page.locator(".notification-trigger").click();
  await expect(page.locator(".notification-item.is-failed")).toContainText("ComfyUI прервал генерацию на этапе сэмплирования.");
});
