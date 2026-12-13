const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow } = require("./helpers.cjs");

async function open(page) {
  await page.goto("/preview/tasks");
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 11");
}
async function select(page, id) {
  await page.locator(`[data-task-key="${id}"]`).click();
  await expect(page.locator("[data-task-inspector]")).not.toHaveAttribute("aria-busy", "true");
}

test("tasks list and inspector fit both themes", async ({ page }, testInfo) => {
  await page.addInitScript(() => sessionStorage.clear());
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await open(page);
    await page.evaluate(() => { document.activeElement?.blur(); window.scrollTo(0, 0); });
    await assertNoViewportOverflow(page, `${theme} tasks`);
    await page.screenshot({ path: testInfo.outputPath(`tasks-${theme}-list.png`), fullPage: true });
    await select(page, "generation:task-image-completed");
    await expect(page.locator("[data-task-detail-body] img")).toBeVisible();
    await expect.poll(() => page.locator("[data-task-detail-body] img").evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
    await assertNoViewportOverflow(page, `${theme} inspector`);
    const actions = await page.locator("[data-task-actions]").boundingBox();
    expect(actions.y + actions.height).toBeLessThanOrEqual(page.viewportSize().height);
    await page.screenshot({ path: testInfo.outputPath(`tasks-${theme}-detail.png`) });
    const violations = (await new AxeBuilder({ page }).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
    expect(violations).toEqual([]);
    await page.locator("[data-task-close]").click();
    await expect(page.locator('[data-task-key="generation:task-image-completed"]')).toBeFocused();
  }
});

test("task filters, empty recovery and invalid dates", async ({ page }) => {
  await open(page);
  await page.locator('label:has([name="kind"][value="lora_training"])').click();
  await expect(page.locator('[name="kind"][value="lora_training"]')).toBeChecked();
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 2");
  await page.locator('[name="state"]').selectOption("completed");
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 1");
  await page.locator('[name="search"]').fill("missing-fixture");
  await expect(page.locator("[data-task-list]")).toContainText("По этим фильтрам задач нет.");
  await page.locator("[data-task-list]").getByRole("button", { name: "Сбросить фильтры" }).click();
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 11");
  const dates = page.getByRole("button", { name: "Фильтр по датам" });
  if (await dates.isVisible()) {
    await expect(page.locator('[name="from"]')).toBeHidden();
    await dates.click();
  }
  await page.locator('[name="from"]').fill("2026-09-02");
  await page.locator('[name="to"]').fill("2026-09-01");
  await expect(page.locator("[data-task-error]")).toContainText("Начальная дата");
});

test("batch expansion and selection survive refresh and reload", async ({ page }) => {
  await open(page);
  const batch = page.locator("[data-task-batch]");
  await batch.locator("summary").click();
  await expect(batch.locator("small")).toContainText("1 готово из 2");
  await select(page, "generation:task-batch-variant-1");
  await page.reload();
  await expect(page.locator("[data-task-detail-title]")).toHaveText("Krea2 · Варианты света");
  await page.locator("[data-task-close]").click();
  await expect(batch).toHaveAttribute("open", "");
  await page.locator("[data-task-refresh]").click();
  await expect(batch.locator(".task-row")).toHaveCount(2);
  await page.locator('[name="state"]').selectOption("completed");
  await expect(batch.locator(".task-row")).toHaveCount(1);
  await batch.getByRole("button", { name: "Детали пакета" }).click();
  await expect(page.locator("[data-task-actions]")).toContainText("Отменить остаток");
  await expect(page.locator("[data-task-detail-body]")).toContainText("Все варианты пакета");
});

test("cancellation requires confirmation and targets the selected source", async ({ page }) => {
  const posts = [];
  await page.route("**/generate/jobs/cancel", async route => {
    posts.push(route.request().postData());
    await route.fulfill({ json: { ok: true } });
  });
  await open(page);
  await select(page, "generation:task-video-queued");
  await page.locator('[data-task-mutation="cancel"]').click();
  await expect(page.locator("[data-task-confirm-back]")).toBeFocused();
  await page.locator("[data-task-confirm-back]").click();
  expect(posts).toHaveLength(0);
  await page.locator('[data-task-mutation="cancel"]').click();
  await page.locator("[data-task-confirm-submit]").click();
  await expect(page.locator("[data-task-action-notice]")).toContainText("Запрос отмены принят");
  expect(posts).toHaveLength(1);
  expect(new URLSearchParams(posts[0]).get("job_id")).toBe("task-video-queued");
  expect(new URLSearchParams(posts[0]).has("csrf")).toBe(true);
  await expect(page.locator("[data-task-detail-title]")).toHaveText("MiniMax H3 · Движение камеры");
});

test("offline refresh retains confirmed state and disables mutations", async ({ page, context }) => {
  await open(page);
  await select(page, "generation:task-video-queued");
  const before = await page.locator(".task-detail-state").innerText();
  const message = await page.locator(".task-detail-message").innerText();
  await context.setOffline(true);
  // A mobile inspector is modal; trigger the same refresh event without leaving it.
  await page.locator("[data-task-refresh]").dispatchEvent("click");
  await expect(page.locator("[data-task-connection]")).toContainText("Нет связи");
  await expect(page.locator('[data-task-mutation="cancel"]')).toBeDisabled();
  expect(await page.locator(".task-detail-state").innerText()).toBe(before);
  expect(await page.locator(".task-detail-message").innerText()).toBe(message);
  await expect(page.locator("[data-task-gpu-position]")).toBeHidden();
  await expect(page.locator("[data-task-gpu-message]")).toContainText("Позиция сейчас не подтверждена");
  await context.setOffline(false);
  await page.locator("[data-task-check]").dispatchEvent("click");
  await expect(page.locator("[data-task-connection]")).toBeHidden();
  await expect(page.locator('[data-task-mutation="cancel"]')).toBeEnabled();
  await expect(page.locator("[data-task-gpu-position]")).toHaveText("Место в очереди: 2");
});

test("expired login clears private list and inspector", async ({ page }) => {
  await open(page);
  await select(page, "generation:task-image-completed");
  await page.route("**/api/tasks?*", route => route.fulfill({ status: 401, json: { error: "login_required" } }));
  await page.locator("[data-task-refresh]").dispatchEvent("click");
  await expect(page.locator("[data-task-inspector]")).not.toHaveAttribute("open", "");
  await expect(page.locator("[data-task-list] .task-row")).toHaveCount(0);
  await expect(page.locator("[data-task-connection]")).toContainText("Сеанс завершён");
});

test("caption retry uses the original job and CSRF header", async ({ page }) => {
  const posts = [];
  await page.route("**/api/lora-training/caption/task-caption-failed/retry", async route => {
    posts.push(route.request());
    await route.fulfill({ json: { ok: true } });
  });
  await open(page);
  await select(page, "lora_caption:task-caption-failed");
  await page.getByRole("button", { name: "Повторить описание" }).click();
  await expect(page.locator("[data-task-action-notice]")).toContainText("Повтор описания принят");
  expect(posts).toHaveLength(1);
  expect(posts[0].method()).toBe("POST");
  expect(posts[0].headers()).toHaveProperty("x-csrf-token");
});

test("pagination restores loaded pages and survives a changed revision", async ({ page }) => {
  let revision = 71;
  await page.addInitScript(() => {
    window.EventSource = class extends EventTarget { constructor() { super(); } close() {} };
  });
  await page.route("**/api/tasks/gpu-snapshots?**", route => {
    const tasks = new URL(route.request().url()).searchParams.getAll("task").map(key => {
      const [kind, id] = key.split(":");
      return { kind, id, available: true, gpu: null };
    });
    return route.fulfill({ json: { snapshot_at: new Date().toISOString(), tasks } });
  });
  await page.route("**/api/tasks?*", async route => {
    const response = await route.fetch();
    const fixture = await response.json();
    const original = fixture.tasks.find(task => task.id === "task-image-completed");
    const tasks = Array.from({ length: 45 }, (_, index) => ({ ...original, id: `page-task-${String(index).padStart(2, "0")}`, created_at: new Date(Date.UTC(2026, 8, 1, 12, 0, -index)).toISOString() }));
    const offset = Number(new URL(route.request().url()).searchParams.get("cursor")) || 0;
    await route.fulfill({ json: { ...fixture, revision, total: 45, tasks: tasks.slice(offset, offset + 40), next_cursor: offset ? "" : "40" } });
  });
  await page.goto("/preview/tasks");
  await expect(page.locator("[data-task-loaded]")).toHaveText("Загружено: 40 из 45");
  revision = 72;
  await page.locator("[data-task-more]").click();
  await expect(page.locator("[data-task-loaded]")).toHaveText("Загружено: 45 из 45");
  await expect(page.locator("[data-task-list] .task-row")).toHaveCount(45);
  await page.reload();
  await expect(page.locator("[data-task-loaded]")).toHaveText("Загружено: 45 из 45");
  await expect(page.locator("[data-task-more]")).toBeHidden();
});

test("late detail cannot overwrite a new selection", async ({ page }) => {
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route("**/api/tasks/detail?kind=generation&id=task-video-queued", async route => {
    const response = await route.fetch();
    await held;
    await route.fulfill({ response }).catch(() => {});
  });
  await open(page);
  const requested = page.waitForRequest("**/api/tasks/detail?kind=generation&id=task-video-queued");
  await page.locator('[data-task-key="generation:task-video-queued"]').click();
  await requested;
  await expect(page.locator("[data-task-detail-title]")).toHaveText("Загрузка задачи...");
  await page.locator("[data-task-close]").click();
  await select(page, "lora_training:task-training-running");
  release();
  await expect(page.locator("[data-task-detail-title]")).toHaveText("Свет предметной съёмки");
  await expect(page.locator("[data-task-detail-body]")).toContainText("Шаг 976");
});

test("revoked selected family returns to accessible tasks", async ({ page }) => {
  await open(page);
  await page.locator('label:has([name="kind"][value="lora_training"])').click();
  await expect(page.locator('[name="kind"][value="lora_training"]')).toBeChecked();
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 2");
  await page.route("**/api/tasks?*", async route => {
    const response = await route.fetch();
    const fixture = await response.json();
    const tasks = fixture.tasks.filter(task => task.kind === "generation");
    await route.fulfill({ json: { ...fixture, access: { generation: true, training: false }, tasks, total: tasks.length } });
  });
  await page.locator("[data-task-refresh]").click();
  await expect(page.locator('[name="kind"][value=""]')).toBeChecked();
  await expect(page.locator('[name="kind"][value="lora_training"]')).toBeDisabled();
  await expect(page.locator("[data-task-count]")).toHaveText("Найдено задач: 7");
});

test("long names and task actions fit at 320px", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "mobile-390", "explicit narrow layout check");
  await page.setViewportSize({ width: 320, height: 740 });
  await page.route("**/api/tasks/detail?kind=generation&id=task-video-queued", async route => {
    const response = await route.fetch();
    const detail = await response.json();
    detail.generation.model_name = "LongName".repeat(14);
    detail.generation.prompt = "LongPrompt".repeat(120);
    await route.fulfill({ json: detail });
  });
  await open(page);
  await assertNoViewportOverflow(page, "320px list");
  await select(page, "generation:task-video-queued");
  await assertNoViewportOverflow(page, "320px long detail");
  const actions = await page.locator("[data-task-actions]").boundingBox();
  expect(actions.y + actions.height).toBeLessThanOrEqual(740);
  await page.screenshot({ path: testInfo.outputPath("tasks-320-long-detail.png") });
});
