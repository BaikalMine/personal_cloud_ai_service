const { test, expect } = require("@playwright/test");
const { installPreviewClock, settlePage, assertNoViewportOverflow, openStudioOptions } = require("./helpers.cjs");

const requiredModules = [
  ["payload", "Не удалось загрузить параметры редактора"], ["submission", "Не удалось загрузить управление запуском"],
  ["assistant", "Не удалось загрузить управление ассистентом"], ["assistant-jobs", "Не удалось загрузить управление ассистентом"],
  ...["history", "results", "lightbox", "batch", "job"].map(name => [name, "Не удалось загрузить результаты и историю"]),
  ...["feedback", "recipes"].map(name => [name, "Не удалось загрузить состояния редактора"]),
];
for (const [module, message] of requiredModules) test(`missing ${module} module blocks submission and offers a reload`, async ({ page }, info) => {
  await installPreviewClock(page);
  const mutations = [];
  page.on("request", request => {
    if (request.method() === "POST" && new URL(request.url()).pathname.startsWith("/generate/")) mutations.push(request.url());
  });
  await page.route(`**/static/generation-${module}.js*`, route => route.fulfill({ contentType: "application/javascript", body: "/* unavailable fixture */" }));
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect(page.locator("[data-comfy-generation]")).toHaveAttribute("data-generation-client", "unavailable");
  const banner = page.getByRole("alert").filter({ hasText: message });
  await expect(banner).toBeVisible();
  await expect(banner.getByRole("button", { name: "Обновить страницу" })).toBeEnabled();
  await expect(page.locator("#generation-submit")).toBeDisabled();
  expect(await page.locator("#generation-form").evaluate(form => form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })))).toBe(false);
  expect(mutations).toEqual([]);
  await assertNoViewportOverflow(page, "unavailable parameter module");
  await page.screenshot({ path: info.outputPath("unavailable-module.png"), fullPage: true });
  await page.unroute(`**/static/generation-${module}.js*`);
  await banner.getByRole("button", { name: "Обновить страницу" }).click();
  await expect(page.locator("[data-comfy-generation]")).toHaveAttribute("data-generation-client", "modular");
});

test("unavailable draft selection is rejected before changing the editor", async ({ page }, info) => {
  await installPreviewClock(page);
  await page.route("**/generate/draft", route => route.fulfill({ json: { draft: {
    revision: 4, values: { template_id: "text-to-image", generation_workflow: "missing-workflow", positive_prompt: "Must not replace the editor" }, assets: [],
  } } }));
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect(page.locator("#generation-draft-bar")).toHaveAttribute("data-state", "conflict");
  await expect(page.locator("#positive-prompt")).toHaveValue("");
  await openStudioOptions(page, "saving");
  await expect(page.locator("#generation-draft-status")).toContainText("Модель черновика сейчас недоступна");
  await expect(page.locator("#generation-draft-local")).toBeEnabled();
  await page.locator("#generation-draft-remote").click();
  await expect(page.locator("#positive-prompt")).toHaveValue("");
  await expect(page.locator("#generation-draft-bar")).toHaveAttribute("data-state", "conflict");
  await assertNoViewportOverflow(page, "incompatible draft recovery");
  await page.screenshot({ path: info.outputPath("incompatible-draft.png"), fullPage: true });
});
