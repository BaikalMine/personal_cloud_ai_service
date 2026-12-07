const { test, expect } = require("@playwright/test");

test.skip(process.env.UI_PREVIEW_BFS !== "true", "Requires ui-preview -bfs");
if (process.env.PLAYWRIGHT_CHANNEL) test.use({ channel: process.env.PLAYWRIGHT_CHANNEL });

test("BFS profiles are opt-in and preserve ordinary reference settings", async ({ page }, info) => {
  const crashes = [];
  page.on("pageerror", error => crashes.push(error.message));
  await page.goto("/preview/generate");
  await page.getByRole("button", { name: /^Видео$/ }).click();
  const selection = page.locator('[name="video_bfs_mode"]');
  const turbo = page.locator('[name="video_bfs_turbo"]');
  await expect(selection).toBeHidden();
  await page.locator("#minimax-video-mode label").filter({ hasText: "По референсам" }).click();
  await expect(selection).toHaveValue("off");
  await expect(page.locator(".source-image-card:visible")).toHaveCount(4);
  await expect(page.locator("#minimax-audio-reference")).toBeVisible();
  await expect(turbo).toBeHidden();

  await selection.selectOption("character");
  await expect(page.locator(".source-image-card:visible")).toHaveCount(1);
  await expect(page.locator("#minimax-audio-reference")).toBeHidden();
  await expect(page.locator("#minimax-bfs-status")).toContainText("Фон, камера и длительность из видео");
  await expect(turbo).not.toBeChecked();
  await turbo.check();
  await expect(page.locator("#minimax-video-turbo")).toBeDisabled();
  await selection.selectOption("motion");
  await expect(page.locator("#minimax-bfs-status")).toContainText("Сцена и персонаж из фото");
  await expect(page.locator('[data-image-slot="1"] [data-image-slot-label]')).toContainText("Фото сцены и персонажа");
  await page.locator("#minimax-bfs-fields").screenshot({ path: info.outputPath("minimax-bfs-controls.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(info.project.use.viewport.width);

  await selection.selectOption("off");
  await expect(turbo).toBeHidden();
  await expect(page.locator(".source-image-card:visible")).toHaveCount(4);
  await expect(page.locator("#minimax-audio-reference")).toBeVisible();
  await expect(page.locator('[name="video_photo_motion"]')).toBeEnabled();
  expect(crashes).toEqual([]);
});

test("BFS offers both historical canvas calculations without changing the default", async ({ page }, info) => {
  await page.route("**/preview/generate", async route => {
    const response = await route.fetch();
    const body = (await response.text())
      .replace('data-max-video-generation-quality="720"', 'data-max-video-generation-quality="1440"')
      .replace("Лимит: 720p", "Лимит: 1440p");
    await route.fulfill({ response, body });
  });
  await page.goto("/preview/generate");
  await page.getByRole("button", { name: /^Видео$/ }).click();
  await page.locator("#minimax-video-mode label").filter({ hasText: "По референсам" }).click();

  const scenario = page.locator('[name="video_bfs_mode"]');
  const sizing = page.locator('[name="video_bfs_canvas"]');
  const quality = page.locator("#minimax-video-quality");
  const resolution = page.locator("#minimax-video-resolution-preview");
  const submitted = () => sizing.evaluate(field => new FormData(field.form).get(field.name));
  await expect(sizing).toBeHidden();
  expect(await submitted()).toBeNull();
  await scenario.selectOption("motion");
  await expect(sizing).toBeVisible();
  await expect(sizing).toHaveValue("current");
  await expect(resolution).toContainText("704 × 1280");
  await sizing.selectOption("long_side");
  await expect(resolution).toContainText("384 × 704");
  expect(await submitted()).toBe("long_side");
  await sizing.selectOption("classic");
  await expect(resolution).toContainText("704 × 1280");
  await quality.selectOption("1080");
  await expect(resolution).toContainText("1088 × 1920");
  expect(await submitted()).toBe("classic");
  await page.locator(".studio-video-frame").screenshot({ path: info.outputPath("bfs-canvas.png") });
  await sizing.selectOption("current");
  await expect(resolution).toContainText("1056 × 1920");
  await sizing.selectOption("classic");
  await scenario.selectOption("off");
  await expect(sizing).toBeDisabled();
  await expect(resolution).toContainText("1056 × 1920");
  expect(await submitted()).toBeNull();
  await scenario.selectOption("motion");
  await expect(sizing).toHaveValue("classic");
  await expect(resolution).toContainText("1088 × 1920");
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(info.project.use.viewport.width);
});
