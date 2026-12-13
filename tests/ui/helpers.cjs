const { expect } = require("@playwright/test");

const previewClock = Date.parse("2026-09-01T07:14:00.000Z");
const clockInstalled = new WeakSet();

const installPreviewClock = async (page) => {
  if (!clockInstalled.has(page)) {
    await page.addInitScript(({ now }) => {
      const NativeDate = Date;
      class PreviewDate extends NativeDate {
        constructor(...args) {
          super(...(args.length ? args : [now]));
        }

        static now() {
          return now;
        }
      }
      PreviewDate.parse = NativeDate.parse;
      PreviewDate.UTC = NativeDate.UTC;
      window.Date = PreviewDate;
    }, { now: previewClock });
    clockInstalled.add(page);
  }
};

const settlePage = async (page) => {
  await page.waitForLoadState("domcontentloaded");
  if (await page.locator("[data-admin-content-page]").count()) {
    await expect(page.locator("[data-admin-content-page]")).toHaveAttribute("data-content-state", "ready");
  }
  if (await page.locator("[data-operations-page]").count()) {
    await expect(page.locator("[data-operations-page]")).toHaveAttribute("data-ops-state", "ready");
  }
  if (await page.locator("[data-training-page]").count()) {
    await expect(page.locator("[data-training-page]")).toHaveAttribute("data-training-state", "ready");
    await expect(page.locator("[data-training-gpu]:not([hidden])").filter({ hasText: /проверяем состояние|данные не получены/ })).toHaveCount(0);
  }
  if (await page.locator("#generation-draft-bar").count()) {
    await expect(page.locator("#generation-draft-bar")).not.toHaveAttribute("data-state", /^(loading|dirty|saving)$/);
  }
  if (await page.locator("[data-dataset-save-state]").count()) {
    await expect(page.locator("[data-dataset-save-state]")).not.toHaveAttribute("data-state", /^(loading|dirty|saving)$/);
  }
  await page.evaluate(async () => {
    if (document.fonts?.ready) await document.fonts.ready;
  });
  await page.addStyleTag({ content: "*, *::before, *::after { animation-duration: 0s !important; transition-duration: 0s !important; scroll-behavior: auto !important; }" });
};

const assertNoViewportOverflow = async (page, label) => {
  const report = await page.evaluate(() => {
    const root = document.documentElement;
    const textSelectors = "main button, main a, main label, main summary, main th, main td, main strong, main p, main small, main span, main output";
    const textOverflow = [...document.querySelectorAll(textSelectors)].flatMap((element) => {
      const rect = element.getBoundingClientRect();
      if (!element.textContent?.trim() || element.children.length || rect.width < 1 || rect.height < 1) return [];
      const style = getComputedStyle(element);
      if (style.display === "inline" || ["hidden", "clip", "auto", "scroll"].includes(style.overflowX) || style.textOverflow === "ellipsis") return [];
      if (element.scrollWidth <= element.clientWidth + 1) return [];
      return [{
        tag: element.tagName.toLowerCase(),
        className: String(element.className || "").slice(0, 120),
        text: element.textContent.trim().replace(/\s+/g, " ").slice(0, 120),
        width: Math.round(element.clientWidth),
        scrollWidth: Math.round(element.scrollWidth),
      }];
    });
    return {
      documentOverflow: Math.max(0, root.scrollWidth - root.clientWidth),
      viewport: root.clientWidth,
      scrollWidth: root.scrollWidth,
      textOverflow,
    };
  });

  expect.soft(report.documentOverflow, `${label}: viewport ${report.viewport}px, document ${report.scrollWidth}px`).toBeLessThanOrEqual(1);
  expect.soft(report.textOverflow, `${label}: text exceeds its own container`).toEqual([]);
};

const expectFocusInside = async (page, selector) => {
  const inside = await page.evaluate((rootSelector) => {
    const root = document.querySelector(rootSelector);
    return Boolean(root && document.activeElement && root.contains(document.activeElement));
  }, selector);
  expect(inside).toBe(true);
};

const openStudioOptions = async (page, tab) => {
  const settings = page.locator("#studio-settings");
  if (!await settings.isVisible()) {
    const configure = page.locator('#studio-configure-tab[aria-selected="false"]:visible');
    if (await configure.isVisible()) await configure.click();
    await page.locator("#studio-settings-open:visible, #studio-settings-mobile-open:visible").click();
  }
  const button = settings.locator(`[data-studio-settings-tab="${tab}"]`);
  await button.click();
  await expect(button).toHaveAttribute("aria-selected", "true");
};

const closeStudioOptions = async (page, { mobileOnly = false } = {}) => {
  const settings = page.locator(mobileOnly ? "#studio-settings:modal" : "#studio-settings");
  if (await settings.isVisible()) {
    await settings.locator(mobileOnly ? "#studio-settings-done" : "#studio-settings-close").click();
    await expect(page.locator("#studio-settings")).toBeHidden();
  }
};

const chooseWorkflow = async (page, id) => {
  await closeStudioOptions(page);
  const dialog = page.locator("#studio-workflow-dialog");
  if (!await dialog.isVisible()) await page.locator("#studio-workflow-open").click();
  await dialog.locator(`[data-preset-id="${id}"]`).click();
  await expect(dialog).not.toBeVisible();
};

module.exports = { installPreviewClock, settlePage, assertNoViewportOverflow, expectFocusInside, openStudioOptions, closeStudioOptions, chooseWorkflow };
