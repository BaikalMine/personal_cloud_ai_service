const { test, expect } = require("@playwright/test");
const { randomInt } = require("node:crypto");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

const panel = page => page.locator("#profile-assistant-models");
const model = (page, id) => page.locator(`[data-assistant-model="${id}"]`);
const open = async (page, path) => {
  await installPreviewClock(page);
  await page.goto(path);
  await settlePage(page);
  await panel(page).locator("summary").click();
};

for (const theme of ["dark", "light"]) {
  test(`model grants persist independently in ${theme}`, async ({ page }, info) => {
    const errors = [];
    page.on("pageerror", error => errors.push(error.message));
    await page.emulateMedia({ colorScheme: theme });
    await open(page, `/admin/users/${randomInt(10000, 900000000)}`);
    const large = model(page, "model-large");
    const vision = model(page, "model-vision");
    await expect(large.locator('[name="granted"]')).not.toBeChecked();
    await expect(vision.locator('[name="granted"]')).not.toBeChecked();
    let body;
    page.on("request", request => {
      if (request.method() === "POST") body = new URLSearchParams(request.postData());
    });
    await large.locator('[name="granted"]').check();
    await large.locator("button").click();
    await expect(panel(page).getByRole("status")).toHaveText("Разрешение модели сохранено.");
    expect(body.get("action")).toBe("update_assistant_model");
    expect(body.get("assistant_model")).toBe("model-large");
    expect(body.get("granted")).toBe("1");
    expect(body.has("can_use_quick_generation")).toBe(false);
    await expect(large.locator('[name="granted"]')).toBeChecked();
    await vision.locator('[name="granted"]').check();
    await vision.locator("button").click();
    await expect(vision.locator('[name="granted"]')).toBeChecked();
    await large.locator('[name="granted"]').uncheck();
    await large.locator("button").click();
    await expect(large.locator('[name="granted"]')).not.toBeChecked();
    await expect(vision.locator('[name="granted"]')).toBeChecked();
    await page.reload();
    await settlePage(page);
    await expect(large.locator('[name="granted"]')).not.toBeChecked();
    await expect(vision.locator('[name="granted"]')).toBeChecked();
    await assertNoViewportOverflow(page, "assistant model grants");
    const axe = await new AxeBuilder({ page }).include("#profile-assistant-models").withTags(["wcag2a", "wcag2aa", "wcag21aa"]).analyze();
    expect(axe.violations).toEqual([]);
    expect(errors).toEqual([]);
    await panel(page).scrollIntoViewIfNeeded();
    await page.screenshot({ path: info.outputPath(`assistant-models-${theme}.png`) });
    const button = await vision.locator("button").boundingBox();
    expect(button.height).toBeGreaterThanOrEqual(44);
  });
}

test("administrator profile has no editable model grants", async ({ page }) => {
  await page.goto("/admin/users/1");
  await settlePage(page);
  await expect(panel(page)).toHaveCount(0);
});

test("retired model remains visible for revocation", async ({ page }) => {
  await open(page, "/admin/users/7");
  await expect(model(page, "retired-model")).toContainText("Нет в каталоге");
  await expect(model(page, "retired-model").locator('[name="granted"]')).toBeChecked();
});

test.describe("native model grant form", () => {
  test.use({ javaScriptEnabled: false });
  test("works without application scripts", async ({ page }) => {
    await page.goto(`/admin/users/${randomInt(10000, 900000000)}`);
    await panel(page).locator("summary").click();
    const large = model(page, "model-large");
    await large.locator('[name="granted"]').check();
    await large.locator("button").click();
    await expect(panel(page).getByRole("status")).toHaveText("Разрешение модели сохранено.");
    await expect(large.locator('[name="granted"]')).toBeChecked();
    await large.locator('[name="granted"]').uncheck();
    await large.locator("button").click();
    await expect(large.locator('[name="granted"]')).not.toBeChecked();
  });
});
