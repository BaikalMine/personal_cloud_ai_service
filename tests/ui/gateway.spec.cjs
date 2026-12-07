const path = require("node:path");
const fs = require("node:fs");
const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow, expectFocusInside, openStudioOptions, chooseWorkflow, closeStudioOptions } = require("./helpers.cjs");
const { installCaptionFixture } = require("./caption-fixture.cjs");

const visualStyle = path.join(__dirname, "visual-stability.css");
const componentVisualStyle = [visualStyle, path.join(__dirname, "component-visual-stability.css")];
const responsiveRoutes = [
  { route: "/preview/generate", snapshot: "generation-step-1.png" },
  { route: "/preview/profile", snapshot: "profile.png" },
  { route: "/preview/invites", snapshot: "invitations.png" },
  { route: "/preview/invite", snapshot: "invite-registration.png" },
  { route: "/preview/users", snapshot: "users.png" },
  { route: "/preview/user", snapshot: "user-detail.png" },
  { route: "/preview/admin", snapshot: "admin-dashboard.png" },
  { route: "/preview/content", snapshot: "ai-content.png" },
  { route: "/preview/suggestions", snapshot: "suggestions.png" },
  { route: "/preview/admin-suggestions", snapshot: "admin-suggestions.png" },
];

const open = async (page, route) => {
  await page.context().clearCookies({ name: "preview_generation_draft" });
  await page.context().clearCookies({ name: "preview_lora_datasets" });
  await installPreviewClock(page);
  const discardPreviousFixture = (dialog) => dialog.type() === "beforeunload" ? dialog.accept() : dialog.dismiss();
  page.on("dialog", discardPreviousFixture);
  try { await page.goto(route, { waitUntil: "domcontentloaded" }); }
  finally { page.off("dialog", discardPreviousFixture); }
  await settlePage(page);
};

const desktopOnly = (testInfo) => {
  test.skip(testInfo.project.name !== "desktop-1440", "interaction and axe checks run once in the canonical desktop project");
};

for (const { route, snapshot } of responsiveRoutes) {
  test(`key surfaces fit every supported viewport: ${route}`, async ({ page }, testInfo) => {
    await open(page, route);
    await assertNoViewportOverflow(page, `${testInfo.project.name} ${route}`);
    await expect(page).toHaveScreenshot(snapshot, { fullPage: true, stylePath: visualStyle });
  });
}

test("results library fits every supported viewport", async ({ page }, testInfo) => {
  await open(page, '/preview/gallery');
  for (const media of await page.locator('[data-gallery-item]:not([data-sensitive="true"]) [data-gallery-preview-src]').all()) {
    await media.scrollIntoViewIfNeeded();
    await expect.poll(() => media.evaluate(item => item.tagName === 'VIDEO' ? item.readyState >= 2 : item.complete && item.naturalWidth > 0)).toBe(true);
  }
  await page.evaluate(() => window.scrollTo(0, 0));
  await assertNoViewportOverflow(page, `${testInfo.project.name} results`);
  await expect(page).toHaveScreenshot('gallery.png', { fullPage: true, stylePath: visualStyle });
});

test("LoRA training surfaces fit every supported viewport", async ({ page }, testInfo) => {
  const surfaces = [
    { route: "/preview/lora-training", snapshot: "lora-training.png" },
    { route: "/preview/admin-lora-training", snapshot: "admin-lora-training.png" },
  ];
  for (const { route, snapshot } of surfaces) {
    await open(page, route);
    await assertNoViewportOverflow(page, `${testInfo.project.name} ${route}`);
    await expect(page).toHaveScreenshot(snapshot, { fullPage: true, stylePath: visualStyle });
  }
});

test("LoRA dataset composer keeps files and captions together", async ({ page }, testInfo) => {
  const { captionAt } = require('./lora-workspace-helpers.cjs');
  desktopOnly(testInfo);
  await open(page, "/preview/lora-training");
  const pixel = fs.readFileSync(path.join(__dirname, "../../docs/frontend/prototype/assets/portrait.jpg"));
  await page.locator("[data-lora-images]").setInputFiles(Array.from({ length: 5 }, (_, index) => ({
    name: `portrait-${index + 1}.jpg`, mimeType: "image/jpeg", buffer: pixel,
  })));
  await expect(page.locator("[data-lora-dataset-grid] .lora-dataset-item")).toHaveCount(5);
  await expect(page.locator("[data-lora-image-count]")).toHaveText("5 изображений");
  await (await captionAt(page)).fill("front portrait, soft daylight");
  await expect(await captionAt(page)).toHaveValue("front portrait, soft daylight");
  await page.locator(".lora-dataset-item .lora-dataset-remove").last().click();
  await expect(page.locator("[data-lora-dataset-grid] .lora-dataset-item")).toHaveCount(4);
  await expect(page.locator("[data-lora-image-count]")).toHaveText("4 изображения");
});

test("LoRA caption editor queues every image by ID without uploading photos twice", async ({ page, context }, testInfo) => {
  desktopOnly(testInfo);
  const queue = await installCaptionFixture(context, { autoComplete: true });
  let legacyUploads = 0;
  page.on("request", request => { if (new URL(request.url()).pathname === "/api/lora-training/caption") legacyUploads++; });

  await open(page, "/preview/lora-training");
  const pixel = fs.readFileSync(path.join(__dirname, "../../docs/frontend/prototype/assets/portrait.jpg"));
  await page.locator("[data-lora-images]").setInputFiles(Array.from({ length: 5 }, (_, index) => ({
    name: `assistant-${index + 1}.jpg`, mimeType: "image/jpeg", buffer: pixel,
  })));
  await page.locator('input[name="trigger_word"]').fill("subject_token");
  await page.locator('[data-training-step="captions"]').click();
  await page.getByRole("button", { name: "Описать пустые" }).click();

  await expect(page.locator("[data-lora-caption-status]")).toContainText("Готово 5");
  const datasetID = await page.locator('[data-dataset-select]').inputValue();
  await expect(page.locator('[data-dataset-save-state]')).toHaveAttribute('data-state', 'saved');
  const view = await (await page.request.get(`/api/lora-datasets/${datasetID}`)).json();
  const captions = view.manifest.images.map(image => image.caption);
  expect(captions).toHaveLength(5);
  expect(captions.every((caption) => caption.startsWith("subject_token,"))).toBe(true);
  expect(queue.posts).toHaveLength(1);
  expect(queue.posts[0].image_ids).toHaveLength(5);
  expect(new Set(queue.posts[0].image_ids).size).toBe(5);
  expect(queue.posts[0].only_empty).toBe(true);
  expect(legacyUploads).toBe(0);
  // The real model's one-image request and max concurrency are tested in PostgreSQL integration.
});

test("suggestion intake and review expose one clear next action", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/suggestions");
  await expect(page.locator('.sg-kind input[name="kind"]')).toHaveCount(4);
  await expect(page.getByRole("button", { name: "Сохранить черновик" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Отправить", exact: true })).toBeVisible();
  await page.locator('.sg-attachments > summary').click();
  await page.locator('input[name="workflow_json"]').setInputFiles({
    name: "portrait-workflow.json",
    mimeType: "application/json",
    buffer: Buffer.from('{"version": 1}'),
  });
  await expect(page.locator("[data-suggestion-file-name]")).toHaveText("portrait-workflow.json");
  await expect(page.locator(".sg-item")).toHaveCount(3);
  await expect(page.locator(".sg-item").nth(2)).toContainText("Комментарий администратора");

  await open(page, "/preview/admin-suggestions");
  await expect(page.locator(".sg-item")).toHaveCount(3);
  await expect(page.getByRole("link", { name: "Скачать проверенный JSON" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Принять в работу" })).toHaveCount(1);
  await expect(page.locator("[data-suggestion-no-files]")).toContainText("только описание");
  await page.locator("[data-suggestion-diagnostics]").first().getByText("Диагностика VirusTotal").click();
  await expect(page.locator("[data-suggestion-diagnostics]").first()).toHaveAttribute("open", "");
});

test("generation wizard covers Krea2, Flux2 and MiniMax", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/generate");
  await page.getByRole("button", { name: /^Изображение$/ }).click();
  await expect(page.locator(".generation-workflow-choice.is-selected")).toContainText("PhotoFlow Krea2");
  await expect(page.locator("#generation-model")).toHaveValue("krea2:test");
  await expect(page.locator("#generation-summary")).toContainText("Текст в изображение");

  await open(page, "/preview/generate");
  await page.getByRole("button", { name: /^Правка фото$/ }).click();
  await chooseWorkflow(page, "photoflow-flux2-edit");
  await expect(page.locator("#generation-model")).toHaveValue("flux2:test");
  const primaryGallery = page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]');
  await primaryGallery.click();
  await page.getByRole("button", { name: "Выбрать AI-Gateway-Krea2-portrait.png" }).click();
  await expect(page.locator('[data-image-slot="1"] [data-image-name]')).toHaveText("AI-Gateway-Krea2-portrait.png");
  await expect(page.locator("#generation-summary")).toContainText("Klein 9B");
  await expect(page.locator("#generation-summary")).toContainText("1 фото (1 из галереи)");
  await settlePage(page);
  const promptBox = await page.locator("#positive-prompt").boundingBox();
  const launchBox = await page.locator("#generation-run-dock").boundingBox();
  expect(launchBox.y, "launch actions must stay below the prompt instead of covering it").toBeGreaterThan(promptBox.y + promptBox.height);
  await expect(page).toHaveScreenshot("generation-flux-summary.png", { fullPage: true, stylePath: visualStyle });

  await open(page, "/preview/generate");
  await page.getByRole("button", { name: /^Видео$/ }).click();
  await expect(page.locator("#generation-model option:checked")).toContainText("FL2VA + REF2VA");
  await expect(page.locator("#prompt-assistant-template")).toHaveValue("minimax-h3-fl2va");
  await expect(page.locator("#positive-prompt")).toHaveAttribute("maxlength", "7000");
  await expect(page.locator("#prompt-assistant-draft")).toHaveAttribute("maxlength", "7000");
  await expect(page.locator("#prompt-assistant-description")).toContainText("T2VA-ассистент");
  await expect(page.locator("#generation-mode-guide-eyebrow")).toHaveText("T2VA · текст в видео");
  await expect(page.locator("#generation-mode-guide-title")).toHaveText("Видео полностью по вашему описанию");
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole("button", { name: "Выбрать AI-Gateway-Krea2-portrait.png" }).click();
  await expect(page.locator("#prompt-assistant-description")).toContainText("I2VA-ассистент");
  await expect(page.locator("#generation-mode-guide-eyebrow")).toHaveText("I2VA · первый кадр");
  await expect(page.locator("#generation-mode-guide-title")).toHaveText("Видео начинается с выбранного фото");
  await page.locator('[data-image-slot="2"] [data-gallery-image-picker-open]').click();
  await page.getByRole("button", { name: "Выбрать AI-Gateway-Krea2-product.png" }).click();
  await expect(page.locator("#prompt-assistant-description")).toContainText("FL2VA-ассистент");
  await expect(page.locator("#generation-mode-guide-eyebrow")).toHaveText("FL2VA · первый и последний кадры");
  await expect(page.locator("#generation-mode-guide-title")).toHaveText("Переход между двумя точными кадрами");
  await page.locator("#minimax-video-mode label").filter({ hasText: "По референсам" }).click();
  await expect(page.locator("#prompt-assistant-template")).toHaveValue("minimax-h3-ref2va");
  await expect(page.locator("#prompt-assistant-description")).toContainText("REF2VA-ассистент");
  await expect(page.locator("#generation-mode-guide-eyebrow")).toHaveText("REF2VA · свободные референсы");
  await expect(page.locator("#generation-mode-guide-title")).toHaveText("Видео по промту и выбранным ориентирам");
  await expect(page.locator(".source-image-card:visible")).toHaveCount(4);
  await expect(page.locator("#minimax-audio-reference")).toBeVisible();
  await expect(page.locator("#minimax-video-reference")).toBeVisible();
  await expect(page.locator("#minimax-video-model-profile")).toContainText("REF2VA · MiniMax_H3_Ref2VA");
  await expect(page.locator("#generation-summary")).toContainText("REF2VA · свободные референсы");
});

test("video prompt assistant can derive an I2VA prompt from the opening frame", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/generate");
  await page.getByRole("button", { name: /^Видео$/ }).click();
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole("button", { name: "Выбрать AI-Gateway-Krea2-portrait.png" }).click();
  await expect(page.locator("#positive-prompt")).toHaveValue("");
  await page.locator("#prompt-assistant-open").click();
  await page.locator("#prompt-assistant-improve").click();

  await expect(page.locator("#prompt-assistant-review")).toBeVisible();
  await expect(page.locator("#prompt-assistant-reference-list li")).toHaveCount(1);
  await expect(page.locator("#prompt-assistant-draft")).not.toHaveValue("");
  await expect(page.locator("#prompt-assistant-state")).toContainText("Вариант подготовлен");
});

test("video reference sources use equal tiles at every viewport", async ({ page }) => {
  await open(page, "/preview/generate");
  await page.getByRole("button", { name: /^Видео$/ }).click();
  await settlePage(page);
  await expect(page.locator("#minimax-video-mode")).toHaveScreenshot("generation-video-modes.png", { stylePath: componentVisualStyle });

  const visibleSlots = page.locator(".source-image-card:visible");
  await expect(visibleSlots).toHaveCount(2);
  const tileBoxes = [];
  for (let index = 0; index < 2; index += 1) {
    const slot = visibleSlots.nth(index);
    const uploadBox = await slot.locator(".studio-device").boundingBox();
    const galleryBox = await slot.locator("[data-gallery-image-picker-open]").boundingBox();
    expect(Math.abs(uploadBox.y - galleryBox.y), `slot ${index + 1} action alignment`).toBeLessThanOrEqual(1);
    tileBoxes.push(uploadBox, galleryBox);
  }
  for (const [index, tileBox] of tileBoxes.entries()) {
    expect(Math.abs(tileBox.width - tileBoxes[0].width), `tile ${index + 1} width`).toBeLessThanOrEqual(1);
    expect(Math.abs(tileBox.height - tileBoxes[0].height), `tile ${index + 1} height`).toBeLessThanOrEqual(1);
  }
  await expect(page.locator("#image-source-fields")).toHaveScreenshot("generation-video-reference-sources.png", { stylePath: componentVisualStyle });
});

test("MiniMax H3 v5 memory modules stay usable at every viewport", async ({ page }, testInfo) => {
  await open(page, "/preview/generate");
  await page.getByRole("button", { name: /^Видео$/ }).click();
  await openStudioOptions(page, "sampling");

  const modules = page.locator(".minimax-optimizations");
  const lowVRAM = modules.locator('input[name="video_low_vram_attention"]');
  const chunkFF = modules.locator('input[name="video_chunk_feed_forward"]');
  await expect(modules.locator(":scope > .video-enhancement")).toHaveCount(5);
  await expect(lowVRAM).not.toBeChecked();
  await expect(chunkFF).not.toBeChecked();

  await lowVRAM.check();
  await chunkFF.check();
  await expect(modules.locator('input[name="video_low_vram_head_chunks"]')).toBeVisible();
  await expect(modules.locator('input[name="video_chunk_feed_forward_chunks"]')).toBeVisible();
  await expect(modules.locator('input[name="video_chunk_feed_forward_threshold"]')).toBeVisible();
  await assertNoViewportOverflow(page, `${testInfo.project.name} MiniMax H3 v5 memory modules`);
});

test("Krea2 exposes the PhotoFlow processing branches as independent modules", async ({ page }) => {
  await open(page, "/preview/generate");
  await page.getByRole("button", { name: /^Изображение$/ }).click();
  await openStudioOptions(page, "sampling");

  const processing = page.locator(".krea-processing");
  const sage = page.locator('input[name="krea_sage_enabled"]');
  const detail = processing.locator('input[name="detail_enabled"]');
  const color = processing.locator('input[name="color_transfer"]');
  const filter = processing.locator('input[name="image_filter_enabled"]');
  await expect(sage).not.toBeChecked();
  await expect(detail).toBeChecked();
  await expect(color).toBeChecked();
  await expect(filter).not.toBeChecked();
  await expect(page.locator("#krea-sage-options")).toBeHidden();

  await page.locator('[data-studio-settings-more] > summary').click();
  await sage.check();
  await expect(page.locator("#krea-sage-options")).toBeVisible();
  await expect(page.locator('select[name="krea_sage_mode"]')).toBeEnabled();
  await openStudioOptions(page, "processing");
  await expect(processing).toBeVisible();
  await expect(page.locator("#krea-detail-options")).toBeVisible();
  await expect(page.locator("#krea-color-options")).toBeVisible();
  await expect(page.locator("#krea-filter-options")).toBeHidden();
  await filter.check();
  await expect(page.locator("#krea-filter-options")).toBeVisible();
  await expect(processing.locator('input[name="image_filter_brightness"]')).toBeEnabled();
  const overflow = await processing.locator(".krea-module").evaluateAll((modules) => modules.map((module) => module.scrollWidth - module.clientWidth));
  expect(overflow.every((difference) => difference <= 1), `module overflow: ${overflow.join(", ")}`).toBeTruthy();
  await settlePage(page);
  await expect(page.locator("#studio-settings")).toHaveScreenshot("generation-krea-processing.png", { stylePath: componentVisualStyle });
});

test("repeat restores the active workflow LoRA stack and strengths", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/generate?variant=preview-1");
  await expect(page.locator("#generation-repeat-notice")).toContainText("Параметры перенесены");
  await expect(page.locator('.krea-lora-row select[name="lora_1"]')).toHaveValue("lenovo_krea2.safetensors");
  await expect(page.locator('.krea-lora-row input[name="lora_model_strength_1"]')).toHaveValue("0.72");
  await expect(page.locator('.krea-lora-row input[name="lora_clip_strength_1"]')).toHaveValue("0.91");
  await expect(page.locator('.krea-lora-row select[name="lora_2"]')).toHaveValue("Krea2-realism-V2.safetensors");
  await expect(page.locator('.krea-lora-row input[name="lora_model_strength_2"]')).toHaveValue("1.15");
  await expect(page.locator('.krea-lora-row input[name="lora_clip_strength_2"]')).toHaveValue("0.84");
  await openStudioOptions(page, "lora");
  await expect(page.locator('.krea-lora-row[data-lora-slots="krea"]').nth(1)).toBeVisible();
  await openStudioOptions(page, "sampling");
  await expect(page.locator('input[name="krea_sage_enabled"]')).toBeChecked();
  await expect(page.locator('select[name="krea_sage_mode"]')).toHaveValue("sageattn_qk_int8_pv_fp16_triton");
  await openStudioOptions(page, "processing");
  await expect(page.locator('input[name="detail_enabled"]')).not.toBeChecked();
  await expect(page.locator("#krea-detail-options")).toBeHidden();
  await expect(page.locator('input[name="color_transfer"]')).not.toBeChecked();
  await expect(page.locator('input[name="image_filter_enabled"]')).toBeChecked();
  await expect(page.locator('input[name="image_filter_contrast"]')).toHaveValue("1.2");
  await expect(page.locator('input[name="image_level_mid"]')).toHaveValue("126");
});

test("controlled generation batches stay clear and usable at every viewport", async ({ page }, testInfo) => {
  await open(page, "/preview/generate");
  await page.getByRole("button", { name: /^Изображение$/ }).click();

  await openStudioOptions(page, "series");
  await page.locator("#generation-batch-enabled").check();
  await page.locator(".generation-batch-mode .ui-segment").filter({ hasText: "Один параметр" }).click();
  await page.locator("#generation-batch-count").fill("3");
  await page.locator("#generation-batch-parameter").selectOption("steps");
  await page.locator("#generation-batch-from").fill("7");
  await page.locator("#generation-batch-to").fill("9");
  await expect(page.locator("#generation-submit")).toHaveText("Запустить 3 варианта");
  await expect(page.locator("#generation-batch-error")).toBeHidden();
  await page.locator("body").evaluate((body) => body.classList.add("visualize-generation-batches"));

  await closeStudioOptions(page, { mobileOnly: true });
  const group = page.locator('section.generation-batch-group[data-batch-id="batch-krea-steps"]');
  if (page.viewportSize().width < 900) await page.locator("#studio-result-tab").click();
  await page.locator('[data-recent-key="batch:batch-krea-steps"]').click();
  await expect(group).toBeVisible();
  await expect(page.locator("#generation-recent-inspector")).toHaveAttribute("role", "dialog");
  await expect(page.locator("#generation-recent-title")).toHaveText("Результаты пакета");
  await expect(group.locator(".generation-job--batch")).toHaveCount(3);
  await expect(group.locator(".generation-batch-progress")).toContainText("2 из 3");
  await page.locator("#generation-batch-viewer-more").click();
  await expect(group.getByRole("button", { name: "Новая ветка" })).toBeVisible();
  await page.locator("#generation-batch-viewer-more").click();
  await settlePage(page);
  await page.locator("#generation-recent-inspector").screenshot({ path: testInfo.outputPath("generation-batch-viewer-v3.png"), style: fs.readFileSync(path.join(__dirname, "component-visual-stability.css"), "utf8") });
  await assertNoViewportOverflow(page, `${testInfo.project.name} generation batch workbench`);
  await page.evaluate(() => {
    window.scrollTo(0, 0);
    document.getElementById("studio-editor").scrollTo(0, 0);
  });
  await settlePage(page);
  await page.screenshot({ path: testInfo.outputPath("generation-batch-workbench-v3.png"), style: fs.readFileSync(visualStyle, "utf8") });

  const compareChecks = group.locator('.generation-batch-compare-toggle input[type="checkbox"]');
  await compareChecks.nth(0).check();
  await group.getByRole("button", { name: "Следующий вариант" }).click();
  await compareChecks.nth(1).check();
  await group.locator('[data-result-action="compare"]').click();
  await expect(page.locator("#generation-batch-compare")).toBeVisible();
  await expect(page.locator(".generation-batch-comparison-item")).toHaveCount(2);
  await expect(page.locator(".generation-batch-differences")).toContainText("Вариант 1: 7");
  await assertNoViewportOverflow(page, `${testInfo.project.name} generation batches`);
  await page.screenshot({ path: testInfo.outputPath("generation-batch-comparison-v3.png"), style: fs.readFileSync(visualStyle, "utf8") });
  await page.locator("#generation-batch-compare-close").click();
  await expect(page.locator("#generation-batch-compare")).toBeHidden();
});

test("prompt assistant review stays readable at every viewport", async ({ page }, testInfo) => {
  await open(page, "/preview/generate?template=image-to-image&workflow=photoflow-flux2-edit&media=1&slot=1&role=identity");
  await expect(page.locator('.generation-workflow-choice.is-selected[data-preset-id="photoflow-flux2-edit"]')).toHaveAttribute("aria-pressed", "true");
  await expect(page.locator('[data-image-slot="1"] [data-image-name]')).toHaveText("AI-Gateway-Krea2-portrait.png");
  await page.locator("#positive-prompt").fill("Сохранить внешность и композицию, заменить куртку на красную кожаную.");
  await page.locator("#prompt-assistant-open").click();
  await page.locator("#prompt-assistant-improve").click();

  const review = page.locator("#prompt-assistant-review");
  await expect(review).toBeVisible();
  await expect(page.locator("#prompt-assistant-reference-list li")).toHaveCount(1);
  await expect(page.locator("#prompt-assistant-reference-count")).toHaveText("1 источник");
  await expect(page.locator("#prompt-assistant-review-meta")).toContainText("460 токенов");
  await page.locator("#prompt-assistant-diff > summary").click();
  await expect(page.locator("#prompt-assistant-diff-suggestion ins").first()).toBeVisible();
  await expect(page.locator("#prompt-assistant-draft")).toHaveValue(/Preserve the subject/);
  await page.locator("#prompt-assistant-diff > summary").click();
  await assertNoViewportOverflow(page, `${testInfo.project.name} prompt assistant review`);
  await page.evaluate(() => {
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
    window.scrollTo(0, 0);
    document.querySelector(".assistant-panel-body").scrollTo(0, 0);
  });
  await settlePage(page);
  await expect(page.locator("#prompt-assistant")).toHaveScreenshot("prompt-assistant-review.png", { stylePath: visualStyle });

  await page.locator("#prompt-assistant-apply").click();
  await expect(review).toBeHidden();
  await expect(page.locator("#prompt-assistant-state")).toContainText("Вариант ассистента применён");
});

test("media library is shared by Krea2, Flux2 and MiniMax", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/gallery");
  await expect(page.locator("[data-gallery-item]")).toHaveCount(6);
  await page.locator("[data-gallery-search]").fill("Flux 2");
  await expect(page.locator("[data-gallery-item]:visible")).toHaveCount(1);
  await page.locator("[data-gallery-search]").fill("");

  await page.locator("[data-gallery-use-open]").first().click();
  await expect(page.locator("#gallery-use-dialog")).toBeVisible();
  await expect(page.locator('#gallery-use-dialog input[name="destination"]')).toHaveCount(5);
  await page.locator('#gallery-use-dialog select[name="workflow"]').selectOption('photoflow-krea2-edit:krea2:test');
  await expect(page.locator('#gallery-use-dialog select[name="slot"] option[value="3"]')).toHaveCount(0);
  await page.locator('#gallery-use-dialog select[name="workflow"]').selectOption('photoflow-flux2-edit:flux2:test');
  await expect(page.locator('#gallery-use-dialog select[name="slot"] option[value="4"]')).toBeEnabled();
  await page.locator('#gallery-use-dialog input[value="last_frame"]').check();
  await expect(page.locator('#gallery-use-dialog select[name="workflow"] option')).toHaveCount(1);
  await expect(page.locator('#gallery-use-dialog select[name="slot"]')).toHaveValue('2');
  await page.locator("[data-gallery-use-close]").last().click();

  await page.locator('.gallery-card-menu summary').first().click();
  await page.locator("[data-gallery-compare]").first().click();
  await expect(page.locator("[data-gallery-compare-grid] figure")).toHaveCount(2);
  await page.keyboard.press("Escape");
  await expect(page.locator("#gallery-compare-dialog")).toBeHidden();

  await page.locator("[data-gallery-select]").first().check();
  await expect(page.locator("[data-gallery-selection-bar]")).toBeVisible();

  for (const target of [
    { workflow: "photoflow-krea2-edit", template: "image-to-image", slot: 2 },
    { workflow: "photoflow-flux2-edit", template: "image-to-image", slot: 4 },
    { workflow: "minimax-h3-video", template: "minimax-h3-video", slot: 3 },
  ]) {
    await open(page, `/preview/generate?template=${target.template}&workflow=${target.workflow}&media=1&slot=${target.slot}&role=style`);
    await expect(page.locator(`.generation-workflow-choice.is-selected[data-preset-id="${target.workflow}"]`)).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator(`[data-image-slot="${target.slot}"] [data-image-name]`)).toHaveText("result-1.jpg");
  }
});

test("notification center fits every viewport", async ({ page }, testInfo) => {
  await open(page, "/preview/generate");
  const trigger = page.getByRole("button", { name: /Задачи: активных 2, непрочитанных 2/ });
  await trigger.click();
  const panel = page.getByRole("dialog", { name: "Задачи и уведомления" });
  await expect(panel).toBeVisible();
  await expect(panel).toContainText("Результат Krea2 сохранён");
  await expect(panel).toContainText("Flux2 не удалось подготовить");
  const box = await panel.boundingBox();
  const viewport = page.viewportSize();
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.y).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
  expect(box.y + box.height).toBeLessThanOrEqual(viewport.height);
  if (viewport.width === 390) {
    const topbar = await page.locator(".user-topbar").boundingBox();
    expect(topbar.height, "the task trigger must not push the mobile menu onto a second row").toBeLessThanOrEqual(70);
  }
  await assertNoViewportOverflow(page, `${testInfo.project.name} notification center`);
  await expect(page).toHaveScreenshot("notification-center.png", { stylePath: visualStyle });
});

test("notification actions open the exact generation", async ({ page }, testInfo) => {
  desktopOnly(testInfo);
  await open(page, "/preview/generate");
  const trigger = page.getByRole("button", { name: /Задачи: активных 2, непрочитанных 2/ });
  await trigger.click();
  await expect(page.getByRole("button", { name: "Закрыть уведомления" })).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(page.getByRole("link", { name: "Настроить" })).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(page.getByRole("button", { name: "Закрыть уведомления" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog", { name: "Задачи и уведомления" })).toBeHidden();
  await expect(trigger).toBeFocused();

  await trigger.click();
  const readRequest = page.waitForRequest((request) => request.url().endsWith("/notifications/read") && request.method() === "POST");
  await page.getByRole("button", { name: "Прочитать все" }).click();
  await readRequest;

  await page.getByRole("link", { name: /Генерация готова/ }).click();
  await expect(page).toHaveURL(/job=job-image-completed/);
  const target = page.locator('[data-job-id="job-image-completed"]');
  await expect(target).toHaveClass(/is-notification-target/);
  await expect(target.locator(".generation-job-details")).toHaveAttribute("open", "");
  await expect(target.locator(".generation-job-timeline li")).toHaveCount(8);
});

test("notification settings disable browser delivery with in-app notifications", async ({ page }, testInfo) => {
  desktopOnly(testInfo);
  await open(page, "/account/profile?tab=notifications");
  const inApp = page.locator('[name="in_app_enabled"]');
  const browser = page.locator('[name="browser_enabled"]');
  await expect(inApp).toBeChecked();
  await inApp.uncheck();
  await expect(browser).not.toBeChecked();
  await expect(browser).toBeDisabled();
  await expect(page.locator("[data-browser-notification-status]")).toContainText(/Разрешение|Заблокированы|не поддерживает/);
});

test("AI content keeps one live card for the whole generation task", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/content");
  await expect(page.locator("[data-content-task-key]")).toHaveCount(4);
  await expect(page.getByText("Учётная запись удалена")).toBeVisible();
  await expect(page.locator("[data-admin-content-page]")).toHaveAttribute("data-content-state", "ready");

  const taskTrigger = page.locator('[data-content-task-key="job-preview-krea"] .content-gallery-preview');
  await taskTrigger.click();
  await expect(page.locator("#content-detail-dialog")).toBeVisible();
  await expectFocusInside(page, "#content-detail-dialog");
  await page.keyboard.press("Tab");
  await expectFocusInside(page, "#content-detail-dialog");
  await page.getByRole("tab", { name: "Этапы", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Стадии задания" })).toBeVisible();
  await page.getByRole("tab", { name: "Промпт", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Запрос пользователя" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Ответ ассистента" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Применённый итоговый промпт" })).toBeVisible();
  await expect(page).toHaveScreenshot("ai-content-task-detail.png", { stylePath: visualStyle });
  await page.keyboard.press("Escape");
  await expect(taskTrigger).toBeFocused();

  await page.locator('[data-content-task-key="job-preview-error"] .content-gallery-preview').click();
  await expect(page.locator("#content-detail-dialog")).toContainText("Выбранная модель больше не доступна в ComfyUI");
});

test("AI content updates only the changed task after an SSE revision", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await page.addInitScript(() => {
    class PreviewEventSource {
      constructor(url) {
        this.listeners = new Map();
        const path = new URL(url, location.href).pathname;
        if (path === '/admin/content/events') window.__previewContentEvents = this;
        if (path === '/notifications/events') window.__previewNotificationEvents = this;
      }
      addEventListener(type, listener) {
        const listeners = this.listeners.get(type) || [];
        listeners.push(listener);
        this.listeners.set(type, listeners);
      }
      emit(type, data) {
        (this.listeners.get(type) || []).forEach((listener) => listener({ data }));
      }
      close() {}
    }
    window.EventSource = PreviewEventSource;
  });
  await page.route("**/preview/content?live=1", async (route) => {
    const response = await route.fetch();
    const updated = (await response.text())
      .replace('data-content-revision="45"', 'data-content-revision="46"')
      .replace(/(data-content-task-key="job-preview-krea" data-content-version=")[^"]+/, "$1live-46")
      .replace("Krea2 / Raw INT8 Mixed", "Krea2 / Live update");
    await route.fulfill({ response, body: updated });
  });

  await open(page, "/preview/content");
  const unchangedTask = page.locator("[data-content-task-key]").nth(1);
  expect(await page.evaluate(() => Boolean(window.__previewContentEvents && window.__previewNotificationEvents && window.__previewContentEvents !== window.__previewNotificationEvents))).toBe(true);
  await unchangedTask.evaluate((element) => { element.dataset.domSentinel = "preserved"; });
  await page.evaluate(() => window.__previewContentEvents.emit("content", "46"));

  await expect(page.locator('[data-content-task-key="job-preview-krea"] .content-gallery-model')).toHaveText("Krea2 / Live update");
  await expect(unchangedTask).toHaveAttribute("data-dom-sentinel", "preserved");
  await expect(page.locator("[data-content-task-key]")).toHaveCount(4);
});

test("studio, image picker and lightbox work from the keyboard", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/generate");
  const imageScenario = page.getByRole("button", { name: /^Правка фото$/ });
  await imageScenario.focus();
  await page.keyboard.press("Enter");
  await expect(imageScenario).toHaveAttribute("aria-pressed", "true");
  await expect(page.locator("#positive-prompt")).toBeVisible();
  await page.locator("#studio-workflow-open").focus();
  await page.keyboard.press("Enter");
  const fluxWorkflow = page.getByRole("button", { name: /Flux2 Редактирование/ });
  await fluxWorkflow.focus();
  await page.keyboard.press("Enter");
  await page.locator("#source-image").focus();
  await expect(page.locator(".studio-device").first()).toHaveCSS("outline-style", "solid");
  const pickerTrigger = page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]');
  await pickerTrigger.focus();
  await page.keyboard.press("Enter");
  await expect(page.locator("#generation-image-picker")).toBeVisible();
  await expectFocusInside(page, "#generation-image-picker");
  await page.keyboard.press("Escape");
  await expect(page.locator("#generation-image-picker")).toBeHidden();
  await expect(pickerTrigger).toBeFocused();

  await open(page, "/preview/gallery");
  const mediaTrigger = page.locator("[data-gallery-open]").first();
  await mediaTrigger.focus();
  await page.keyboard.press("Enter");
  await expect(page.locator("#gallery-lightbox")).toBeVisible();
  await expectFocusInside(page, "#gallery-lightbox");
  await page.keyboard.press("Tab");
  await expectFocusInside(page, "#gallery-lightbox");
  await page.keyboard.press("Escape");
  await expect(page.locator("#gallery-lightbox")).toBeHidden();
  await expect(mediaTrigger).toBeFocused();
});

test("preview exposes loading, empty, error, sensitive, offline, queued and completed states", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/components");
  await expect(page.locator(".ui-status-banner.is-loading")).toBeVisible();
  await expect(page.locator(".ui-status-banner.is-error")).toBeVisible();

  await open(page, "/preview/gallery-empty");
  await expect(page.locator(".ui-empty-state, .empty-state")).toBeVisible();

  await open(page, "/preview/gallery");
  await expect(page.locator('[data-gallery-item][data-sensitive="true"]')).toHaveCount(1);
  await expect(page.locator('[data-gallery-item][data-sensitive="true"] img')).not.toHaveAttribute('src', /.+/);
  await expect(page.getByText("Контент 18+")).toBeVisible();

  await open(page, "/preview/admin");
  await expect(page.locator(".dependency-state.offline").first()).toContainText("Нет связи");

  await open(page, "/preview/generate");
  await expect(page.locator("#generation-recent-list")).toContainText("В очереди");
  await expect(page.locator("#generation-recent-list")).toContainText("Готово");
  await expect(page.locator("#generation-recent-list")).toContainText("Ошибка");
});

test("operations center puts live work and failures before analytics", async ({ page }, testInfo) => {
  desktopOnly(testInfo);

  await open(page, "/preview/admin");
  await expect(page.getByRole("heading", { name: "Операции", exact: true })).toBeVisible();
  await expect(page.locator("[data-ops-attention] .operations-attention-row")).toHaveCount(5);
  await expect(page.locator("[data-active-job]")).toHaveCount(2);
  await expect(page.locator(".operations-queue")).toContainText("ComfyUI выполняет текущую задачу");
  await expect(page.locator(".operations-job-row.is-overdue")).toContainText("Без изменений");
  await expect(page.locator(".system-history-summary > div")).toHaveCount(4);
  await expect(page.locator(".system-history-markers line")).toHaveCount(3);

  const workers = page.locator(".operations-worker-details");
  await workers.locator("summary").focus();
  await page.keyboard.press("Enter");
  await expect(workers).toHaveAttribute("open", "");
  await expect(workers.locator("[data-worker-key]").first()).toBeVisible();
});

test("critical product surfaces have no serious axe violations", async ({ page }, testInfo) => {
  desktopOnly(testInfo);
  const routes = ["/preview/components", "/preview/generate", "/preview/gallery", "/preview/profile", "/preview/invites", "/preview/users", "/preview/content", "/preview/admin", "/preview/suggestions", "/preview/admin-suggestions", "/preview/lora-training", "/preview/admin-lora-training"];
  const routeViolations = [];

  for (const route of routes) {
    await open(page, route);
    const result = await new AxeBuilder({ page })
      .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"])
      .analyze();
    const violations = result.violations
      .filter((entry) => entry.impact === "critical" || entry.impact === "serious")
      .map((entry) => ({
        id: entry.id,
        impact: entry.impact,
        help: entry.help,
        targets: entry.nodes.map((node) => node.target.join(" ")),
      }));
    if (violations.length) routeViolations.push({ route, violations });
  }
  expect(routeViolations, JSON.stringify(routeViolations, null, 2)).toEqual([]);
});
