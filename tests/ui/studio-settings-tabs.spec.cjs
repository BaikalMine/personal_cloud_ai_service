const { test, expect } = require("@playwright/test");
const { assertNoViewportOverflow, installPreviewClock, settlePage } = require("./helpers.cjs");

const desktopViewport = { width: 1440, height: 900 };
const mobileViewport = { width: 390, height: 844 };
const sections = ["size", "sampling", "lora", "processing", "series", "saving"];
const tab = (dialog, name) => dialog.locator(`[data-studio-settings-tab="${name}"]`);
const panel = (dialog, name) => dialog.locator(`[data-studio-settings-panel="${name}"]`);

async function openPreview(page) {
  await installPreviewClock(page);
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect(page.locator("#generation-model")).not.toHaveValue("");
}

async function expectOpenSettings(dialog, modal) {
  await expect(dialog).toBeVisible();
  await expect(dialog).toHaveRole("dialog");
  await expect.poll(() => dialog.evaluate(element => element.matches(":modal"))).toBe(modal);
  if (!modal) await expect(dialog).not.toHaveCSS("position", /^(absolute|fixed)$/);
}

async function expectSection(dialog, name) {
  await expect(tab(dialog, name)).toHaveAttribute("aria-selected", "true");
  await expect(dialog.getByRole("tab", { selected: true })).toHaveCount(1);
  await expect(panel(dialog, name)).toBeVisible();
  await expect(panel(dialog, name)).toHaveRole("tabpanel");
  await expect(dialog.locator("[data-studio-settings-panel]:visible")).toHaveCount(1);
}

async function selectSection(dialog, name) {
  await tab(dialog, name).click();
  await expectSection(dialog, name);
}

async function expectArrowNavigation(page, dialog, key, next) {
  await page.keyboard.press(key);
  const destination = tab(dialog, next);
  await expect(destination).toBeFocused();
  if (await destination.getAttribute("aria-selected") !== "true") await page.keyboard.press("Enter");
  await expectSection(dialog, next);
}

async function resizeSettings(page, dialog, viewport, opener, modal) {
  await page.setViewportSize(viewport);
  // Resizing may close settings or change the mode in place; neither should discard edits.
  await expect.poll(() => dialog.evaluate((element, expectedModal) =>
    !element.open || element.matches(":modal") === expectedModal, modal)).toBe(true);
  if (!await dialog.isVisible()) await opener.click();
  await expectOpenSettings(dialog, modal);
}

test("desktop quick generation opens inline settings with six keyboard-accessible tabs", async ({ page, viewport }) => {
  test.skip(viewport?.width < desktopViewport.width, "Requires a desktop project viewport.");
  await openPreview(page);
  const dialog = page.locator("#studio-settings");
  await expect(dialog).toBeHidden();
  await page.locator("#studio-settings-open").click();
  await expectOpenSettings(dialog, false);
  await expect(dialog.getByRole("tablist").getByRole("tab")).toHaveCount(sections.length);

  for (const name of sections) await selectSection(dialog, name);
  const saving = panel(dialog, "saving");
  await expect(saving.locator("#generation-draft-save")).toBeVisible();
  await expect(saving.locator("[data-collection-studio] [data-collection-select]")).toBeVisible();

  await selectSection(dialog, "size");
  for (const dimension of ["width", "height"]) {
    await expect(panel(dialog, "size").locator(`#generation-${dimension}`)).toBeEditable();
  }
  await assertNoViewportOverflow(page, "desktop inline Size settings");
  await tab(dialog, "size").focus();
  await expectArrowNavigation(page, dialog, "ArrowRight", "sampling");
  await expectArrowNavigation(page, dialog, "ArrowLeft", "size");
});

test("mobile settings use a modal and keep image and series edits across tabs and resize", async ({ page, viewport }) => {
  test.skip(viewport?.width !== mobileViewport.width, "Starts in the phone project viewport.");
  await openPreview(page);
  const dialog = page.locator("#studio-settings");
  const mobileOpen = page.locator("#studio-settings-mobile-open");
  const desktopOpen = page.locator("#studio-settings-open");
  const done = dialog.locator("#studio-settings-done");
  await expect(dialog).toBeHidden();
  await mobileOpen.click();
  await expectOpenSettings(dialog, true);

  await selectSection(dialog, "size");
  const width = panel(dialog, "size").locator("#generation-width");
  const height = panel(dialog, "size").locator("#generation-height");
  await width.fill("1600");
  await height.fill("1200");
  await height.blur();
  await selectSection(dialog, "series");
  const batch = panel(dialog, "series").locator("#generation-batch-enabled");
  await batch.check();
  await selectSection(dialog, "saving");

  async function expectEdits() {
    await selectSection(dialog, "size");
    await expect(width).toHaveValue("1600");
    await expect(height).toHaveValue("1200");
    await selectSection(dialog, "series");
    await expect(batch).toBeChecked();
  }

  await expectEdits();
  await resizeSettings(page, dialog, desktopViewport, desktopOpen, false);
  await expectEdits();
  await resizeSettings(page, dialog, mobileViewport, mobileOpen, true);
  await expectEdits();
  await assertNoViewportOverflow(page, "mobile modal Series settings");
  await expect.poll(() => dialog.evaluate(element => {
    const rect = element.getBoundingClientRect();
    return Math.max(0, -rect.left, rect.right - document.documentElement.clientWidth, element.scrollWidth - element.clientWidth);
  }), { message: "mobile settings modal has no horizontal overflow" }).toBeLessThanOrEqual(1);

  await done.click();
  await expect(dialog).toBeHidden();
});

test("preflight jumps into the owning tab and opens a nested setting", async ({ page, viewport }) => {
  await openPreview(page);
  await page.route("**/generate/preflight", route => route.fulfill({ json: {
    ok: false, checks: [{ state: "error", field: "krea_sage_enabled", label: "SageAttention", message: "Проверьте параметр." }],
  } }));
  await page.locator("#positive-prompt").fill("A quiet street at dusk.");
  await page.locator("#generation-preflight-button").click();
  await page.getByRole("button", { name: "Открыть настройку: SageAttention" }).click();
  const dialog = page.locator("#studio-settings");
  await expectOpenSettings(dialog, viewport.width < 900);
  await expectSection(dialog, "sampling");
  await expect(dialog.locator("details[data-studio-settings-more]")).toHaveAttribute("open", "");
  await expect(dialog.locator('[name="krea_sage_enabled"]')).toBeFocused();
});
