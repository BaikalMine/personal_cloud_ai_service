const path = require("node:path");
const { chromium, expect } = require("@playwright/test");

async function main() {
  const [base, output] = process.argv.slice(2);
  if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(base) || !output || !process.env.ADMIN_PASSWORD) {
    throw new Error("Expected a loopback staging Gateway and temporary login.");
  }
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    for (const width of [390, 1440]) {
      const context = await browser.newContext({ viewport: { width, height: 900 }, locale: "ru-RU" });
      const page = await context.newPage();
      const errors = [];
      page.on("pageerror", error => errors.push(error.message));
      await page.goto(base + "/login");
      await page.locator('input[name="login"]').fill(`h3-bfs-browser-${width}`);
      await page.locator('input[name="password"]').fill(process.env.ADMIN_PASSWORD);
      await page.locator('form:has(input[name="login"]) button[type="submit"]').click();
      await page.waitForURL(url => url.pathname !== "/login");
      await page.goto(base + "/generate");
      await page.getByRole("button", { name: /^Видео$/ }).click();
      const mode = page.locator('[name="video_bfs_mode"]');
      const turbo = page.locator('[name="video_bfs_turbo"]');
      const frames = page.locator('#minimax-video-mode input[value="frames"]');
      if (await frames.isEnabled()) {
        await frames.locator("..").click();
        await expect(mode).toBeHidden();
      }
      await page.locator("#minimax-video-mode label").filter({ hasText: "По референсам" }).click();
      await expect(mode).toHaveValue("off");
      await expect(turbo).toBeHidden();
      await expect(page.locator(".source-image-card:visible")).toHaveCount(4);
      await mode.selectOption("character");
      await expect(page.locator(".source-image-card:visible")).toHaveCount(1);
      await expect(page.locator("#minimax-audio-reference")).toBeHidden();
      await expect(turbo).not.toBeChecked();
      await turbo.check();
      await expect(page.locator("#minimax-video-turbo")).toBeDisabled();
      await mode.selectOption("motion");
      await expect(page.locator("#minimax-bfs-status")).toContainText("Сцена и персонаж из фото");
      await page.locator("#minimax-bfs-fields").screenshot({ path: path.join(output, `bfs-${width}.png`) });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
      await mode.selectOption("off");
      await expect(turbo).toBeHidden();
      await expect(page.locator(".source-image-card:visible")).toHaveCount(4);
      await expect(page.locator("#minimax-audio-reference")).toBeVisible();
      await expect(page.locator('[name="video_photo_motion"]')).toBeEnabled();
      expect(errors).toEqual([]);
      await context.close();
    }
  } finally {
    await browser.close();
  }
  console.log("BFS Video browser checks passed at 390 and 1440 px.");
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
