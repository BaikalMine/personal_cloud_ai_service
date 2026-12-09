const { test, expect } = require("@playwright/test");
const { settlePage, chooseWorkflow, openStudioOptions, closeStudioOptions } = require("./helpers.cjs");

test("Detailer is visible from quick H3 motion without advanced settings", async ({ page }) => {
  await page.goto("/preview/generate?basic_settings=1");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "minimax-h3-motion");
  const shortcut = page.locator("[data-aihub-video-tools] [data-video-open-processing]");
  await expect(shortcut).toBeVisible();
  await expect(shortcut).toContainText("Detailer");
  await shortcut.click();
  const detailer = page.locator('[name="video_v12_detailer"]');
  await expect(detailer).toBeVisible();
  await detailer.check();
  const resolution = page.locator('[name="video_v12_detailer_quality"]');
  await expect(resolution).toHaveValue("1080");
  await resolution.selectOption("1440");
  await expect(page.locator("#minimax-detailer-experimental")).toBeVisible();
  await closeStudioOptions(page);
  await chooseWorkflow(page, "minimax-h3-video");
  await page.locator('[name="video_mode"][value="references"]').check();
  await page.locator('[name="video_bfs_mode"]').selectOption("motion");
  await page.locator("[data-video-open-processing]").click();
  await expect(detailer).toBeVisible();
  await closeStudioOptions(page);
  await page.locator('[name="video_bfs_mode"]').selectOption("character");
  await expect(page.locator("[data-video-open-processing]")).not.toContainText("Detailer");
  await page.locator('[name="video_bfs_mode"]').selectOption("off");
  await page.locator('[name="video_photo_motion"]').check();
  await page.locator("[data-video-motion-processing-host] [data-video-open-processing]").click();
  await expect(detailer).toBeVisible();
  await closeStudioOptions(page);
  await page.locator('[name="video_photo_motion_parts"]').check();
  await expect(page.locator("[data-video-open-processing]")).not.toContainText("Detailer");
  await expect(detailer).toBeHidden();
});

test("H3 motion exposes three separate operations and keeps inactive media out of launches", async ({ page }, info) => {
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  let body;
  await page.route("**/generate/upload/image", route => route.fulfill({ json: { name: "mascot.png", subfolder: "users/preview" } }));
  await page.route("**/generate/upload/video", route => route.fulfill({ json: { name: "motion.mp4", subfolder: "users/preview" } }));
  await page.route("**/generate/preview/video", route => route.fulfill({ status: 422 }));
  await page.route("**/generate/preflight", route => {
    body = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "minimax-h3-motion");
  const action = page.getByRole("combobox", { name: "Задача", exact: true });
  const task = page.locator('[name="aihub_task"]');
  await expect(action).toHaveValue("replace_all");
  await expect(action.locator("option")).toHaveText(["Генерация", "Заменить всё", "Заменить только персонажа · эксперимент"]);
  await action.selectOption("generate");
  await expect(task).toBeHidden();
  await expect(page.locator("#minimax-video-reference")).toBeHidden();
  await page.locator("#positive-prompt").fill("A toy train travels through a forest.");
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_mode")).toBe("photo");
  expect(body.get("aihub_task")).toBe("reference");
  expect(body.get("input_video")).toBe("");
  expect(body.get("input_image")).toBe("");

  await action.selectOption("replace_all");
  await expect(task).toBeVisible();
  await expect(page.locator("#minimax-video-reference")).toBeVisible();
  await expect(page.locator("#aihub-pose-status")).toHaveText("Добавьте фото персонажа");
  await expect(action).toHaveJSProperty("validationMessage", "");
  await page.locator("#minimax-video-file").setInputFiles({ name: "motion.mp4", mimeType: "video/mp4", buffer: Buffer.from("fixture") });
  await page.locator("#generation-submit").click();
  await expect(page.locator("#source-image")).toBeFocused();
  await page.locator("#source-image").setInputFiles({
    name: "mascot.png", mimeType: "image/png",
    buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64"),
  });
  await expect(page.locator('[data-image-slot="1"] [data-image-role]')).toHaveValue("identity");
  await page.locator("#generation-model").selectOption("minimax:aihub-regular");
  await openStudioOptions(page, "processing");
  await page.locator('[name="aihub_reference_detail"]').selectOption("geometry");
  await closeStudioOptions(page);
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_reference_detail")).toBe("geometry");
  expect(body.get("aihub_match_duration")).toBe("true");
  expect(body.get("image_role_1")).toBe("identity");

  await task.selectOption("pose_transfer");
  await openStudioOptions(page, "processing");
  await page.locator('[name="video_rtx_enabled"]').check();
  await closeStudioOptions(page);
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_task")).toBe("pose_transfer");
  expect(body.has("aihub_motion_control")).toBe(false);
  expect(body.get("input_video")).toBe("users/preview/motion.mp4");

  await action.selectOption("replace_character_only");
  await expect(task).toBeHidden();
  await expect(page.locator("#aihub-pose-status")).toContainText("Фон, камера и длительность");
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_task")).toBe("replace_character_only");
  expect(body.get("video_aspect_source")).toBe("video");
  expect(body.get("aihub_match_duration")).toBe("true");
  expect(body.has("aihub_motion_control")).toBe(false);
  expect(body.get("video_rtx_enabled")).not.toBe("true");
  await expect(page.locator('[name="video_rtx_enabled"]')).toBeDisabled();
  await action.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("h3-motion-three-operations.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

  await action.selectOption("generate");
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_task")).toBe("reference");
  expect(body.get("input_video")).toBe("");
  await openStudioOptions(page, "saving");
  await page.locator("#generation-draft-save").click();
  await expect(page.locator("#generation-draft-status")).toHaveText("Сохранено");
  await page.reload();
  await settlePage(page);
  await expect(action).toHaveValue("generate");
  await action.selectOption("replace_all");
  await expect(page.locator("#minimax-video-reference")).toBeVisible();
  await expect(page.locator('[name="input_video"]')).toHaveValue("users/preview/motion.mp4");
  await chooseWorkflow(page, "aihub-minimax-h3");
  await expect(action).toBeHidden();
  await expect(task).toHaveValue("reference");
  expect(errors).toEqual([]);
});

test("AIHUB editing and audio controls follow active modes", async ({ page }, info) => {
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "aihub-minimax-h3");
  const task = page.locator('[name="aihub_task"]');
  const audio = page.locator('[name="aihub_audio_reference"]');
  await expect(task).toHaveValue("reference");
  await task.selectOption("replace_clothing");
  await openStudioOptions(page, "audio");
  await expect(audio).toBeDisabled();
  await page.locator('[name="aihub_audio_source"]').selectOption("original");
  await audio.check();
  await page.locator('[name="aihub_t8"]').check();
  await audio.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("aihub-editing.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('[name="aihub_mode"][value="photo"]').check();
  await openStudioOptions(page, "audio");
  await expect(task).toBeDisabled();
  await expect(audio).toBeDisabled();
  await page.locator('[name="aihub_audio_source"]').selectOption("ltx");
  await expect(audio).toBeEnabled();
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator('[name="aihub_mode"][value="carousel"]').check();
  await expect(task).toBeDisabled();
  await expect(audio).toBeDisabled();
  await page.locator('[name="aihub_mode"][value="video"]').check();
  await expect(task).toHaveValue("replace_clothing");
  expect(errors).toEqual([]);
});

test("photo replacement keeps reference timing without sending source pixels as an aligned guide", async ({ page }) => {
  let body;
  await page.route("**/generate/upload/image", route => route.fulfill({ json: { name: "toy.png", subfolder: "users/preview" } }));
  await page.route("**/generate/upload/video", route => route.fulfill({ json: { name: "motion.mp4", subfolder: "users/preview" } }));
  await page.route("**/generate/preview/video", route => route.fulfill({ status: 422 }));
  await page.route("**/generate/preflight", route => {
    body = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "aihub-minimax-h3");
  const usePhoto = page.locator("#aihub-use-photo-identity");
  const guide = page.locator("#aihub-motion-guide");
  await page.locator("#generation-model").selectOption("minimax:aihub-v1");
  await expect(usePhoto).toBeHidden();
  await page.locator("#source-image").setInputFiles({
    name: "toy.png", mimeType: "image/png",
    buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64"),
  });
  await page.locator("#minimax-video-file").setInputFiles({ name: "motion.mp4", mimeType: "video/mp4", buffer: Buffer.from("synthetic") });
  await guide.check();
  await expect(page.locator("#aihub-motion-guide-status")).toContainText("Может сохранить внешность из видео");
  await usePhoto.click();
  await expect(page.locator('[name="aihub_task"]')).toHaveValue("replace_character");
  await expect(page.locator('[data-image-slot="1"] [data-image-role]')).toHaveValue("identity");
  await expect(guide).not.toBeChecked();
  await expect(page.locator("#aihub-match-duration")).toBeChecked();
  await page.locator("#positive-prompt").fill("Replace the toy mascot while keeping the original timing.");
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_task")).toBe("replace_character");
  expect(body.get("image_role_1")).toBe("identity");
  expect(body.get("aihub_match_duration")).toBe("true");
  expect(body.get("aihub_motion_guide")).toBe("false");
});

test("character-only mode keeps video geometry and leaves the existing editor unchanged", async ({ page }, info) => {
  let body;
  await page.route("**/generate/upload/image", route => route.fulfill({ json: { name: "mascot.png", subfolder: "users/preview" } }));
  await page.route("**/generate/upload/video", route => route.fulfill({ json: { name: "motion.mp4", subfolder: "users/preview" } }));
  await page.route("**/generate/preview/video", route => route.fulfill({ status: 422 }));
  await page.route("**/generate/preflight", route => {
    body = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "aihub-minimax-h3");
  const task = page.getByLabel("Задача по видео");
  await task.selectOption("replace_character_only");
  await expect(page.locator("#aihub-pose-status")).toContainText("Внешность и лицо");
  await page.locator("#source-image").setInputFiles({
    name: "mascot.png", mimeType: "image/png",
    buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64"),
  });
  await page.locator("#minimax-video-file").setInputFiles({ name: "motion.mp4", mimeType: "video/mp4", buffer: Buffer.from("fixture") });
  await page.locator('[data-image-slot="1"] [data-image-role]').selectOption("identity");
  await expect(page.locator("#aihub-pose-status")).toContainText("Фон, камера и длительность из исходного видео");
  await expect(page.locator("#aihub-match-duration")).toBeDisabled();
  await expect(page.locator("#minimax-video-aspect")).toBeDisabled();
  await expect(page.locator("#minimax-video-resolution-preview")).toContainText("Размер по видео");
  await task.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("aihub-character-only.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.locator("#positive-prompt").fill("Replace only the mascot.");
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_task")).toBe("replace_character_only");
  for (const [field, value] of Object.entries({
    aihub_match_duration: "true", video_aspect_source: "video", video_use_source_aspect: "true",
    video_swap_dimensions: "false", aihub_motion_guide: "false", aihub_mask: "none", image_role_1: "identity",
  })) expect(body.get(field), field).toBe(value);
  await task.selectOption("replace_character");
  await expect(page.locator("#aihub-match-duration")).toBeEnabled();
  await expect(page.locator("#aihub-motion-guide")).toBeVisible();
});

test("pose transfer keeps the identity photo and hides RGB guide controls", async ({ page }, info) => {
  let body;
  await page.route("**/generate/upload/image", route => route.fulfill({ json: { name: "toy.png", subfolder: "users/preview" } }));
  await page.route("**/generate/upload/video", route => route.fulfill({ json: { name: "motion.mp4", subfolder: "users/preview" } }));
  await page.route("**/generate/preview/video", route => route.fulfill({ status: 422 }));
  await page.route("**/generate/preflight", route => {
    body = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "minimax-h3-motion");
  const model = page.locator("#generation-model");
  const task = page.locator('[name="aihub_task"]');
  const hint = page.locator("#aihub-pose-status");
  const guide = page.locator("#aihub-motion-guide");
  await model.selectOption("minimax:aihub-v1");
  await task.selectOption("pose_transfer");
  await expect(hint).toContainText("Выберите MiniMax H3 Ref2VA");
  await model.selectOption("minimax:aihub-regular");
  await expect(hint).toContainText("Добавьте фото персонажа");
  await page.locator("#source-image").setInputFiles({
    name: "toy.png", mimeType: "image/png",
    buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64"),
  });
  await page.locator("#minimax-video-file").setInputFiles({ name: "motion.mp4", mimeType: "video/mp4", buffer: Buffer.from("synthetic") });
  await expect(page.locator('[data-image-slot="1"] [data-image-role]')).toHaveValue("identity");
  await expect(hint).toContainText("движения и длительность из видео");
  await expect(guide).toBeHidden();
  await expect(page.locator("#aihub-match-duration")).toBeHidden();
  await task.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("aihub-pose-transfer.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.locator("#positive-prompt").fill("Animate the mascot from the appearance reference.");
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_task")).toBe("pose_transfer");
  expect(body.get("generation_workflow")).toBe("minimax-h3-motion");
  expect(body.get("image_role_1")).toBe("identity");
  expect(body.get("aihub_match_duration")).toBe("true");
  expect(body.get("aihub_motion_guide")).toBe("false");
  expect(body.get("aihub_mask")).toBe("none");
  await chooseWorkflow(page, "aihub-minimax-h3");
  await expect(guide).toBeVisible();
  await expect(task).toHaveValue("reference");
});

test("AIHUB offers a compact V3 video reference only for RGB workflow", async ({ page }) => {
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "aihub-minimax-h3");
  const task = page.locator('[name="aihub_task"]');
  const prompt = page.locator("#positive-prompt");
  await task.selectOption("replace_clothing");
  await prompt.fill("Original AIHUB prompt");
  await chooseWorkflow(page, "minimax-h3-motion");
  await expect(task).toHaveValue("motion_transfer");
  await expect(prompt).toHaveValue("");
  await prompt.fill("Independent motion prompt");
  await expect(page.locator("#aihub-pose-status")).toHaveText("Добавьте фото персонажа");
  await expect(page.locator("#aihub-motion-guide")).toBeHidden();
  await openStudioOptions(page, "processing");
  const detail = page.locator('[name="aihub_reference_detail"]');
  const mask = page.locator('[name="aihub_mask"]');
  await expect(detail).toHaveValue("original");
  await detail.selectOption("detailed");
  await mask.selectOption("sam3");
  await detail.selectOption("geometry");
  await expect(mask).toBeHidden();
  await expect(page.locator('[name="aihub_motion_turbo"]')).toBeEnabled();
  await expect(page.locator('[name="aihub_match_duration"]')).toBeDisabled();
  await detail.selectOption("detailed");
  await expect(mask).toHaveValue("sam3");
  await closeStudioOptions(page, { mobileOnly: true });
  await task.selectOption("pose_transfer");
  await expect(detail).toBeDisabled();
  await task.selectOption("motion_transfer");
  await expect(detail).toHaveValue("detailed");
  await chooseWorkflow(page, "aihub-minimax-h3");
  await expect(task).toHaveValue("replace_clothing");
  await expect(prompt).toHaveValue("Original AIHUB prompt");
  await expect(detail).toBeDisabled();
  await chooseWorkflow(page, "minimax-h3-motion");
  await expect(task).toHaveValue("motion_transfer");
  await expect(prompt).toHaveValue("Independent motion prompt");
  await expect(detail).toHaveValue("detailed");
});

test("H3 Motion keeps Ref2VA when enabling its native Turbo and RTX", async ({ page }) => {
  let body;
  await page.route("**/generate/preflight", route => {
    body = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "minimax-h3-motion");
  await expect(page.locator("#generation-model")).toHaveValue("minimax:aihub-regular");
  await page.locator("#aihub-motion-action").selectOption("generate");
  await page.locator('[data-aihub-speed="fast"]').click();
  await expect(page.locator('[data-aihub-speed="fast"]')).toHaveAttribute("aria-pressed", "true");
  await openStudioOptions(page, "sampling");
  const turbo = page.locator('[name="aihub_motion_turbo"]');
  await expect(turbo).toBeChecked();
  await expect(page.locator('[name="aihub_steps"]')).toHaveValue("4");
  await expect(page.locator("#generation-model")).toHaveValue("minimax:aihub-regular");
  await openStudioOptions(page, "processing");
  await page.locator('[name="video_rife_enabled"]').check();
  await page.locator('[name="video_rife_multiplier"]').selectOption("2");
  await expect(page.locator('[name="video_interpolation_engine"]')).toBeHidden();
  await closeStudioOptions(page);
  await page.locator("#positive-prompt").fill("A wind-up robot rolls across a table.");
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => body?.get("aihub_motion_turbo")).toBe("true");
  expect(body.get("aihub_steps")).toBe("4");
  expect(body.get("video_rife_enabled")).toBe("true");
  expect(body.get("video_rife_multiplier")).toBe("2");
  expect(body.get("model")).toBe("minimax:aihub-regular");
});

test("native canvas stays within H3 Motion", async ({ page }, info) => {
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, "minimax-h3-motion");
  await page.locator('#generation-model').selectOption('minimax:aihub-regular');
  const task = page.locator('[name="aihub_task"]');
  const canvas = page.locator('[name="aihub_motion_canvas"]');
  const anchor = page.locator('[name="aihub_motion_anchor"]');
  await task.selectOption("pose_transfer");
  await openStudioOptions(page, "processing");
  await canvas.selectOption("portrait_720");
  await expect(anchor).toBeEnabled();
  await expect(page.locator('[name="aihub_half_resolution"]')).toBeDisabled();
  await expect(page.locator('#minimax-video-resolution-preview')).toContainText("704 × 1280");
  await page.screenshot({path: info.outputPath("h3-motion-native-canvas.png")});
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await closeStudioOptions(page, {mobileOnly: true});
  await chooseWorkflow(page, "aihub-minimax-h3");
  for (const control of [canvas, anchor]) await expect(control).toBeDisabled();
});
