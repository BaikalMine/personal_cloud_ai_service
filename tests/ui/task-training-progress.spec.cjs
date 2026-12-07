const { test, expect } = require("@playwright/test");
const { assertNoViewportOverflow } = require("./helpers.cjs");

async function openTraining(page, steps) {
  await page.addInitScript(() => {
    sessionStorage.clear();
    window.EventSource = class extends EventTarget { close() {} };
  });
  await page.route("**/api/tasks/detail?kind=lora_training&id=task-training-running", async route => {
    const response = await route.fetch();
    const detail = await response.json();
    Object.assign(detail.training, steps);
    await route.fulfill({ json: detail });
  });
  await page.goto("/preview/tasks");
  await page.locator('[data-task-key="lora_training:task-training-running"]').click();
  await expect(page.locator("[data-task-inspector]")).not.toHaveAttribute("aria-busy", "true");
  await expect(page.locator("[data-task-detail-title]")).toHaveText("Свет предметной съёмки");
}

for (const { name, step, total, percent } of [
  { name: "fractional percentage", step: 5, total: 12, percent: 41 },
  { name: "zero steps", step: 0, total: 1600, percent: 0 },
  { name: "all steps", step: 1600, total: 1600, percent: 100 },
]) {
  test(`running training shows exact progress: ${name}`, async ({ page }, testInfo) => {
    await openTraining(page, { training_step: step, training_total_steps: total });
    const body = page.locator("[data-task-detail-body]");
    await expect(body.locator(".task-detail-state")).toContainText(`${percent}% обучения`);
    await expect(body.locator(".task-detail-state")).not.toContainText("оценка");
    await expect(body.getByText(`Шаг ${step} из ${total}`, { exact: true })).toBeVisible();
    const progress = body.getByRole("progressbar", { name: "Прогресс шагов обучения" });
    await expect(progress).toHaveAttribute("value", String(percent));
    await expect(progress).toHaveAttribute("max", "100");
    await expect(body.getByText("Точный прогресс обучения пока недоступен.")).toHaveCount(0);
    await assertNoViewportOverflow(page, "training progress");
    if (name === "fractional percentage") await page.screenshot({ path: testInfo.outputPath("training-progress.png") });
  });
}

for (const { name, steps } of [
  { name: "missing", steps: {} },
  { name: "partial", steps: { training_step: 10 } },
  { name: "zero total", steps: { training_step: 0, training_total_steps: 0 } },
  { name: "step beyond total", steps: { training_step: 11, training_total_steps: 10 } },
  { name: "negative step", steps: { training_step: -1, training_total_steps: 10 } },
  { name: "non-integer step", steps: { training_step: 1.5, training_total_steps: 10 } },
]) {
  test(`running training does not invent progress: ${name}`, async ({ page }, testInfo) => {
    await openTraining(page, steps);
    const body = page.locator("[data-task-detail-body]");
    await expect(body.getByText("Точный прогресс обучения пока недоступен.", { exact: true })).toBeVisible();
    await expect(body.locator(".task-detail-state")).not.toContainText(/%|оценка/);
    await expect(body.locator("progress")).toHaveCount(0);
    if (name === "missing") await page.screenshot({ path: testInfo.outputPath("training-progress-unavailable.png") });
  });
}

test("comparison exposes frame progress independently of completed training", async ({ page }) => {
  await openTraining(page, {
    stage: "Сравниваем версии LoRA",
    progress: 94,
    training_telemetry: { step: 1600, total_steps: 1600, average_loss: 0.125 },
    training_comparison: { live: true, completed: 3, total: 12, active_step: 400 },
  });
  const body = page.locator("[data-task-detail-body]");
  await expect(body.locator(".task-detail-state")).toContainText("Кадр 4 из 12");
  await expect(body.locator(".lora-training-stats")).toContainText("Шаг 400");
  await expect(body.getByRole("progressbar", { name: "Прогресс тестовых кадров" })).toHaveAttribute("value", "25");
  await expect(body.getByText("Точный прогресс обучения пока недоступен.")).toHaveCount(0);
  await assertNoViewportOverflow(page, "checkpoint comparison progress");
});

test("evaluation remains indeterminate after the last frame was saved", async ({ page }) => {
  const before = new Date(Date.now() - 5 * 60 * 1000).toISOString();
  await openTraining(page, {
    stage: "Оцениваем сходство и промпт",
    message: "Сравниваем с эталонами",
    progress: 95,
    training_comparison: { live: true, completed: 12, total: 12 },
    training_run: { comparison_planned: true, phases: [
      { key: "render", outcome: "completed", started_at: before, finished_at: before, done: 12, total: 12 },
      { key: "review", started_at: before, activity_at: before },
    ] },
  });
  const body = page.locator("[data-task-detail-body]");
  const bar = body.getByRole("progressbar", { name: "Оценка тестовых кадров" });
  await expect(bar).toBeVisible();
  await expect(bar).not.toHaveAttribute("value", "95");
  expect(await bar.getAttribute("value")).toBeNull();
  await expect(body.getByText("Нет новых сообщений от этапа: 5 мин.")).toBeVisible();
  await assertNoViewportOverflow(page, "checkpoint evaluation");
});
