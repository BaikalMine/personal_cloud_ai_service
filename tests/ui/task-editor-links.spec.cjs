const fs = require("node:fs");
const path = require("node:path");
const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { settlePage, assertNoViewportOverflow } = require("./helpers.cjs");
const { installCaptionFixture } = require("./caption-fixture.cjs");
const { inline, captionAt } = require('./lora-workspace-helpers.cjs');

const saved = page => expect(page.locator("[data-dataset-save-state]")).toHaveAttribute("data-state", "saved");
const dataset = async (page, id) => (await page.request.get(`/api/lora-datasets/${id}`)).json();
const frameURL = (view, index = 1) => `/train-lora?${new URLSearchParams({ dataset: view.dataset.id, image: view.manifest.images[index].id, asset: view.manifest.images[index].asset_id })}`;
const source = async (page, context) => {
  await installCaptionFixture(context);
  await page.goto("/preview/lora-training"); await settlePage(page);
  await page.locator('[name="name"]').fill("Исходный портретный набор для обучения и проверки подписей");
  await page.locator('[name="trigger_word"]').fill("person_x");
  await page.locator("[data-lora-images]").setInputFiles(["portrait.jpg", "portrait-2.jpg"].map(name => ({
    name, mimeType: "image/jpeg", buffer: fs.readFileSync(path.join(__dirname, "../../docs/frontend/prototype/assets", name)),
  })));
  await expect(page.locator(".lora-dataset-item")).toHaveCount(2); await saved(page);
  for (let i = 0; i < 2; i++) await (await captionAt(page, i)).fill(`original frame ${i + 1}`);
  await saved(page);
  return dataset(page, await page.locator("[data-dataset-select]").inputValue());
};
const newerSet = async page => {
  await page.locator("[data-dataset-new]").click();
  await page.locator('[name="name"]').fill("Другой рабочий набор"); await saved(page);
  return page.locator("[data-dataset-select]").inputValue();
};
const sourceVersion = async page => {
  await page.locator("[data-dataset-versions]").click();
  await page.getByRole("button", { name: "Зафиксировать версию" }).click();
  const row = page.locator("[data-version-id]"); await expect(row).toHaveCount(1);
  const id = await row.getAttribute("data-version-id"); await page.keyboard.press("Escape"); return id;
};
const taskLink = async (page, kind, id, url, label, viaRow = false) => {
  await page.route("**/api/tasks/detail?*", async route => {
    const response = await route.fetch(); const detail = await response.json();
    if (detail.kind === kind && detail.id === id) { detail.open_url = url; detail.open_label = label; }
    await route.fulfill({ response, json: detail });
  });
  if (viaRow) {
    await page.route(/\/api\/tasks(?:\?|$)/, async route => {
      const response = await route.fetch(), data = await response.json();
      data.tasks.find(task => task.kind === kind && task.id === id).next_action = kind === "lora_caption" ? "open_caption" : "open_training";
      await route.fulfill({ json: data });
    });
    await page.goto("/preview/tasks");
    await page.locator(`[data-task-row-key="${kind}:${id}"] [data-task-row-action]`).click();
  } else {
    await page.goto(`/preview/tasks?task=${kind}:${id}`);
    await page.locator("[data-task-actions]").getByRole("link", { name: label, exact: true }).click();
  }
};
const writes = page => {
  const requests = [];
  page.on("request", request => { if (request.method() === "POST") requests.push(request); });
  return requests;
};
const themes = async (page, info, prefix, selector) => {
  await settlePage(page);
  for (const theme of ["dark", "light"]) {
    await page.emulateMedia({ colorScheme: theme });
    await assertNoViewportOverflow(page, `${prefix} ${theme}`);
    const issues = (await new AxeBuilder({ page }).include(selector).analyze()).violations.filter(item => ["serious", "critical"].includes(item.impact));
    expect(issues).toEqual([]);
    await page.screenshot({ path: info.outputPath(`${prefix}-${theme}.png`) });
  }
};

test.beforeEach(async ({ page }) => page.on("pageerror", error => { throw error; }));

test("caption row action opens its exact frame without starting a new description", async ({ page, context }) => {
  const original = await source(page, context); await newerSet(page);
  const posts = writes(page);
  await taskLink(page, "lora_caption", "task-caption-failed", frameURL(original), "Открыть кадр в редакторе", true);
  await expect(inline(page).locator("[data-caption-title]")).toHaveText("Кадр 2 из 2");
  await expect(inline(page).locator("[data-caption-text]")).toHaveValue("original frame 2");
  await expect(page.locator("[data-dataset-select]")).toHaveValue(original.dataset.id);
  expect(posts).toHaveLength(0);
});

test("training row action opens the immutable version without restoring or training", async ({ page, context }) => {
  await source(page, context); const versionID = await sourceVersion(page);
  const posts = writes(page);
  await taskLink(page, "lora_training", "task-training-completed", `/train-lora?version=${versionID}`, "Открыть исходную версию", true);
  await expect(page.locator("[data-dataset-dialog-title]")).toHaveText("Исходная версия обучения");
  await expect(page.locator("[data-version-id]")).toHaveAttribute("data-version-id", versionID);
  expect(posts).toHaveLength(0);
});

test("caption task opens the exact older frame, saves and returns to the selected task", async ({ page, context }, info) => {
  const original = await source(page, context); const newer = await newerSet(page);
  const posts = writes(page);
  await taskLink(page, "lora_caption", "task-caption-completed", frameURL(original), "Открыть кадр в редакторе");
  await expect(inline(page)).toBeVisible();
  await expect(inline(page).locator("[data-caption-title]")).toHaveText("Кадр 2 из 2");
  await expect(inline(page).locator("[data-caption-text]")).toHaveValue("original frame 2");
  await expect(page.locator("[data-dataset-select]")).toHaveValue(original.dataset.id);
  await expect.poll(() => inline(page).locator("[data-caption-image]").evaluate(image => image.complete && image.naturalWidth > 0)).toBe(true);
  expect(posts).toHaveLength(0);
  await themes(page, info, "task-frame", "[data-caption-inline]");
  await inline(page).locator("[data-caption-text]").fill("Corrected second frame");
  await inline(page).locator("[data-caption-save]").click(); await saved(page);
  await page.reload();
  await expect(inline(page).locator("[data-caption-text]")).toHaveValue("Corrected second frame");
  expect((await dataset(page, original.dataset.id)).manifest.images[1].caption).toBe("person_x, Corrected second frame");
  expect((await dataset(page, newer)).manifest.images).toHaveLength(0);
  expect(posts.every(request => new URL(request.url()).pathname === `/api/lora-datasets/${original.dataset.id}/save`)).toBe(true);
  await page.goBack();
  await expect(page.locator("[data-task-detail-title]")).toHaveText("Керамическая чашка");
  expect(new URL(page.url()).searchParams.get("task")).toBe("lora_caption:task-caption-completed");
});

test("training task opens its immutable version and restores only after an explicit action", async ({ page, context }, info) => {
  const original = await source(page, context);
  const versionID = await sourceVersion(page);
  await (await captionAt(page)).fill("newer manual working caption"); await saved(page);
  const posts = writes(page);
  await taskLink(page, "lora_training", "task-training-completed", `/train-lora?version=${versionID}`, "Открыть исходную версию");
  await expect(page.locator("[data-dataset-dialog-title]")).toHaveText("Исходная версия обучения");
  await expect(page.locator("[data-version-id]")).toHaveAttribute("data-version-id", versionID);
  await expect(page.locator(".lora-dataset-item")).toHaveCount(0);
  expect(posts).toHaveLength(0);
  await themes(page, info, "task-version", "[data-dataset-dialog]");
  await expect(page.getByRole("button", { name: "Восстановить копию" })).toBeInViewport();
  await page.getByRole("button", { name: "Восстановить копию" }).click();
  await expect(page.locator("[data-dataset-dialog]")).not.toBeVisible();
  const copyID = await page.locator("[data-dataset-select]").inputValue();
  expect(copyID).not.toBe(original.dataset.id);
  await expect(await captionAt(page)).toHaveValue("original frame 1");
  expect((await dataset(page, original.dataset.id)).manifest.images[0].caption).toBe("person_x, newer manual working caption");
  expect(posts.map(request => new URL(request.url()).pathname)).toEqual([`/api/lora-datasets/versions/${versionID}/restore`]);
  expect(posts[0].headers()).toHaveProperty("x-csrf-token");
  await expect(page).toHaveURL(new RegExp(`dataset=${copyID}$`));
  await page.reload();
  await expect(page.locator("[data-dataset-select]")).toHaveValue(copyID);
  await expect(page.locator("[data-dataset-dialog]")).not.toBeVisible();
});

test("a replaced or removed linked frame never opens a different image", async ({ page, context }) => {
  const original = await source(page, context); const posts = writes(page);
  for (const query of [
    { dataset: original.dataset.id, image: original.manifest.images[1].id, asset: "replacement" },
    { dataset: original.dataset.id, image: "removed", asset: original.manifest.images[1].asset_id },
  ]) {
    await page.goto(`/train-lora?${new URLSearchParams(query)}`);
    await expect(page.locator("[data-dataset-feedback]")).toContainText("Кадр из ссылки удалён или заменён");
    await expect(inline(page)).not.toBeVisible();
    await expect(page.locator("[data-dataset-select]")).toHaveValue(original.dataset.id);
    await expect(page.locator(".lora-dataset-item")).toHaveCount(2);
  }
  expect(posts).toHaveLength(0);
});

test("retry after a linked dataset failure loads the requested ID and frame", async ({ page, context }) => {
  const original = await source(page, context); const newer = await newerSet(page); let failures = 1;
  const loads = []; const posts = writes(page);
  await page.route("**/api/lora-datasets/*", async route => {
    const pathname = new URL(route.request().url()).pathname;
    if (route.request().method() === "GET" && /^\/api\/lora-datasets\/[^/]+$/.test(pathname)) loads.push(pathname);
    if (pathname === `/api/lora-datasets/${original.dataset.id}` && failures-- > 0) {
      await route.fulfill({ status: 503, json: { error: "Связь временно недоступна" } }); return;
    }
    await route.fallback();
  });
  await page.goto(frameURL(original));
  await expect(page.locator("[data-dataset-save-state]")).toHaveAttribute("data-state", "error");
  await expect(inline(page)).not.toBeVisible();
  await expect(page.locator('[name="name"]')).toBeDisabled();
  await expect(page.locator("[data-dataset-save]")).toHaveAccessibleName("Повторить загрузку");
  expect(loads).not.toContain(`/api/lora-datasets/${newer}`);
  await page.locator("[data-dataset-save]").click();
  await expect(inline(page).locator("[data-caption-text]")).toHaveValue("original frame 2");
  expect(loads.filter(value => value === `/api/lora-datasets/${original.dataset.id}`)).toHaveLength(2);
  expect(posts).toHaveLength(0);
});

test("missing linked datasets require an explicit choice to recover", async ({ page, context }) => {
  const original = await source(page, context); const posts = writes(page);
  await page.goto("/train-lora?dataset=missing-dataset");
  await expect(page.locator("[data-dataset-save-state]")).toHaveAttribute("data-state", "error");
  await expect(page.locator(".lora-dataset-item")).toHaveCount(0);
  await expect(page.locator(`[data-dataset-select] option[value="${original.dataset.id}"]`)).toBeAttached();
  await page.locator("[data-dataset-select]").selectOption(original.dataset.id);
  await expect(page.locator(".lora-dataset-item")).toHaveCount(2);
  await saved(page); expect(posts).toHaveLength(0);
});

test("missing versions and ambiguous links do not restore or load an unrelated dataset", async ({ page, context }) => {
  await source(page, context); const posts = writes(page);
  await page.goto("/train-lora?version=missing-version");
  await expect(page.locator("[data-dataset-dialog-content]")).toContainText("Исходная версия больше недоступна");
  await expect(page.getByRole("button", { name: "Восстановить копию" })).toHaveCount(0);
  await expect(page.locator(".lora-dataset-item")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(page).not.toHaveURL(/version=/);
  await page.goto("/train-lora?dataset=other&version=source");
  await expect(page.locator("[data-dataset-feedback]")).toContainText("Некорректный адрес набора");
  await expect(page.locator(".lora-dataset-item")).toHaveCount(0);
  await expect(page.locator("[data-dataset-dialog]")).not.toBeVisible();
  expect(posts).toHaveLength(0);
});

test("caption series opens the recorded working dataset without choosing a frame", async ({ page, context }) => {
  const original = await source(page, context); await newerSet(page); const posts = writes(page);
  await taskLink(page, "lora_caption_series", "task-caption-series-preview", `/train-lora?dataset=${original.dataset.id}`, "Открыть рабочий набор");
  await expect(page.locator("[data-dataset-select]")).toHaveValue(original.dataset.id);
  await expect(page.locator(".lora-dataset-item")).toHaveCount(2);
  await expect(inline(page)).not.toBeVisible();
  expect(posts).toHaveLength(0);
});

test("version retry retains its ID and a late reply cannot replace another dialog", async ({ page, context }, info) => {
  test.skip(info.project.name !== "desktop-1440", "request ordering runs once");
  const original = await source(page, context); const versionID = await sourceVersion(page); const posts = writes(page);
  let mode = "fail", release, received;
  const gate = new Promise(resolve => { release = resolve; });
  const entered = new Promise(resolve => { received = resolve; });
  await page.route(`**/api/lora-datasets/versions/${versionID}`, async route => {
    if (mode === "fail") return route.fulfill({ status: 503, json: { error: "Временно нет связи" } });
    if (mode === "late") {
      const response = await route.fetch(); received(); await gate; await route.fulfill({ response }); return;
    }
    await route.fallback();
  });
  try {
    await page.goto(`/train-lora?version=${versionID}`);
    await expect(page.locator("[data-dataset-dialog-content]")).toContainText("Временно нет связи");
    mode = "ok"; await page.getByRole("button", { name: "Проверить снова" }).click();
    await expect(page.locator("[data-version-id]")).toHaveAttribute("data-version-id", versionID);
    await expect(page.locator("[data-dataset-feedback]")).toBeHidden();
    await page.keyboard.press("Escape");
    mode = "late"; await page.goto(`/train-lora?version=${versionID}`); await entered;
    await page.keyboard.press("Escape");
    await expect(page.locator(`[data-dataset-select] option[value="${original.dataset.id}"]`)).toBeAttached();
    await page.locator("[data-dataset-versions]").click();
    await expect(page.locator("[data-version-id]")).toHaveCount(1);
    const response = page.waitForResponse(value => new URL(value.url()).pathname === `/api/lora-datasets/versions/${versionID}`);
    release(); await response;
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    await expect(page.locator("[data-dataset-dialog-title]")).toHaveText("Версии набора");
    await expect(page.locator("[data-dialog-status]")).toContainText("Версии хранятся 30 дней");
    await expect(page.locator("[data-version-id]")).toHaveCount(1);
    expect(posts).toHaveLength(0);
  } finally { release(); }
});

test("new and deleted datasets do not retain the previous editor address", async ({ page, context }, info) => {
  test.skip(info.project.name !== "desktop-1440", "address lifecycle runs once");
  const original = await source(page, context);
  await page.goto(`/train-lora?dataset=${original.dataset.id}`); await saved(page);
  const newer = await newerSet(page);
  expect(new URL(page.url()).searchParams.get("dataset")).toBe(newer);
  const confirmations = [];
  page.once("dialog", dialog => { confirmations.push(dialog.type()); return dialog.accept(); });
  await page.locator("[data-dataset-delete]").click();
  await expect(page.locator("[data-dataset-feedback]")).toContainText("Рабочий набор удалён");
  expect(confirmations).toEqual(["confirm"]);
  expect(new URL(page.url()).searchParams.has("dataset")).toBe(false);
  await page.reload();
  await expect(page.locator('[data-dataset-select]')).toHaveValue('');
  await expect(page.locator('.lora-dataset-item')).toHaveCount(0);
  await page.locator('[data-dataset-select]').selectOption(original.dataset.id);
  await expect(page.locator("[data-dataset-select]")).toHaveValue(original.dataset.id);
});

test("linked version and frame controls remain available at 320px", async ({ page, context }, info) => {
  test.skip(info.project.name !== "mobile-390", "extra narrow acceptance runs once");
  await page.setViewportSize({ width: 320, height: 740 });
  const original = await source(page, context); const versionID = await sourceVersion(page);
  await page.goto(`/train-lora?version=${versionID}`);
  await expect(page.getByRole("button", { name: "Восстановить копию" })).toBeInViewport();
  await themes(page, info, "version-320", "[data-dataset-dialog]");
  await page.keyboard.press("Escape"); await page.goto(frameURL(original));
  await inline(page).locator('[data-caption-save]').scrollIntoViewIfNeeded();
  await expect(inline(page).locator("[data-caption-save]")).toBeInViewport();
  await themes(page, info, "frame-320", "[data-caption-inline]");
});

test("returning during an unfinished dataset load resumes the same target", async ({ page, context }, info) => {
  test.skip(info.project.name !== "desktop-1440", "page lifecycle ordering runs once");
  const original = await source(page, context); const posts = writes(page);
  let release, received, loads = 0;
  const gate = new Promise(resolve => { release = resolve; });
  const entered = new Promise(resolve => { received = resolve; });
  await page.route(`**/api/lora-datasets/${original.dataset.id}`, async route => {
    loads += 1;
    if (loads === 1) {
      received(); await gate;
      await route.fulfill({ status: 503, json: { error: "Late old failure" } }); return;
    }
    await route.fallback();
  });
  try {
    await page.goto(frameURL(original)); await entered;
    await expect(page.locator("[data-dataset-save-state]")).toHaveAttribute("data-state", "loading");
    await page.evaluate(() => {
      window.dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true }));
      window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }));
    });
    await expect(inline(page).locator("[data-caption-text]")).toHaveValue("original frame 2");
    expect(loads).toBe(2); expect(posts).toHaveLength(0);
    const response = page.waitForResponse(value => value.status() === 503 && new URL(value.url()).pathname === `/api/lora-datasets/${original.dataset.id}`);
    release(); await response;
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    await saved(page);
    await expect(inline(page).locator("[data-caption-text]")).toHaveValue("original frame 2");
  } finally { release(); }
});
