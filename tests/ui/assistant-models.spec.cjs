const { test, expect } = require("@playwright/test");
const { settlePage, installPreviewClock, assertNoViewportOverflow, openStudioOptions } = require("./helpers.cjs");

const choice = page => page.locator("#prompt-assistant-model");
async function fixture(page, { loseReceipt = false, theme = "dark" } = {}) {
  const state = { job: null, posts: 0, gets: 0, catalog: "available", reject: false, body: null };
  await installPreviewClock(page);
  await page.addInitScript(theme => localStorage.setItem("ai_gateway_theme", theme), theme);
  page.on("dialog", dialog => dialog.accept());
  await page.route("**/preview/generate**", async route => {
    const url = new URL(route.request().url());
    url.searchParams.set("assistant_models", state.catalog);
    const response = await route.fetch({ url: url.href });
    await route.fulfill({ response });
  });
  await page.route("**/generate/prompt-assistant/jobs**", async route => {
    const request = route.request();
    if (request.method() === "POST") {
      state.posts++;
      state.body = new URLSearchParams(request.postData());
      if (state.reject) return route.fulfill({ status: 403, json: { error: "Доступ к этой модели отозван администратором." } });
      state.job = { id: state.body.get("request_id"), context: state.body.get("context"), original: state.body.get("prompt"),
        state: "queued", status: "Ожидаем совместимого исполнителя; GPU свободен", expires_at: new Date(Date.now() + 86400000).toISOString(),
        result: { prompt: "A detailed ceramic vase in soft daylight.", model: state.body.get("assistant_model"), references: [], correlation_id: state.body.get("request_id") } };
      if (loseReceipt) return route.abort();
    } else state.gets++;
    return route.fulfill({ status: request.method() === "POST" ? 202 : 200, json: state.job });
  });
  await page.goto("/preview/generate?assistant_models=available");
  await settlePage(page);
  await page.locator("#positive-prompt").fill("A ceramic vase on a table.");
  await page.locator("#prompt-assistant-open").click();
  await page.locator("#prompt-assistant-options > summary").click();
  return state;
}
async function save(page) {
  if (await page.locator("#prompt-assistant").isVisible()) await page.keyboard.press("Escape");
  await openStudioOptions(page, "saving");
  await page.locator("#generation-draft-save").click();
  await expect(page.locator("#generation-draft-status")).toHaveText("Сохранено");
}
async function reopen(page) {
  await page.locator("#prompt-assistant-open").click();
  if (await page.locator("#prompt-assistant-options").getAttribute("open") === null) await page.locator("#prompt-assistant-options > summary").click();
}

for (const theme of ["light", "dark"]) test(`model selection survives lost receipt and reload in ${theme}`, async ({ page }, info) => {
  const state = await fixture(page, { loseReceipt: true, theme });
  await expect(choice(page).locator("option")).toHaveCount(4);
  await expect(choice(page).locator('option[value=""]')).toHaveText("Gemma 4 e4b");
  await choice(page).selectOption("large-text");
  await assertNoViewportOverflow(page, "assistant model choice");
  await page.screenshot({ path: info.outputPath(`assistant-model-${theme}.png`) });
  await page.locator("#prompt-assistant-improve").click();
  await expect(page.locator("#prompt-assistant-cancel")).toBeVisible();
  expect(state.body.get("assistant_model")).toBe("large-text");
  expect(JSON.parse(state.body.get("context")).assistantModel).toBe("large-text");
  const id = state.job.id;
  await save(page);
  state.job.state = "completed";
  await page.reload(); await settlePage(page); await reopen(page);
  await expect(choice(page)).toHaveValue("large-text");
  await expect(page.locator("#prompt-assistant-draft")).toHaveValue(state.job.result.prompt);
  await expect(page.locator("#prompt-assistant-draft")).not.toBeFocused();
  await expect(page.locator("#positive-prompt")).toHaveValue("A ceramic vase on a table.");
  expect(state.posts).toBe(1); expect(state.job.id).toBe(id);
  await expect(page.locator("#prompt-assistant-apply")).toBeEnabled();
  await choice(page).selectOption("vision");
  await expect(page.locator("#prompt-assistant-apply")).toBeDisabled();
});

test("revoked saved choice never falls back and cached result remains available", async ({ page }) => {
  const state = await fixture(page);
  await choice(page).selectOption("large-text");
  await page.locator("#prompt-assistant-improve").click();
  await save(page);
  state.catalog = "revoked";
  state.job.state = "completed";
  await page.reload(); await settlePage(page); await reopen(page);
  await expect(choice(page)).toHaveValue("large-text");
  await expect(page.locator("#prompt-assistant-model-status")).toContainText("недоступна");
  await expect(page.locator("#prompt-assistant-improve")).toBeDisabled();
  await expect(page.locator("#prompt-assistant-draft")).toHaveValue(state.job.result.prompt);
  await expect(page.locator("#prompt-assistant-apply")).toBeEnabled();
  await choice(page).selectOption("");
  await expect(page.locator("#prompt-assistant-improve")).toBeEnabled();
  await expect(page.locator("#prompt-assistant-apply")).toBeDisabled();
  expect(state.posts).toBe(1);
});

test("permission rejection does not leave a phantom pending job", async ({ page }) => {
  const state = await fixture(page);
  state.reject = true;
  await choice(page).selectOption("vision");
  await page.locator("#prompt-assistant-improve").click();
  await expect(page.locator("#prompt-assistant-state")).toContainText("отозван");
  await expect(page.locator("#prompt-assistant-cancel")).toBeHidden();
  await expect(page.locator("#prompt-assistant-improve")).toBeEnabled();
  expect(state.posts).toBe(1); expect(state.job).toBeNull();
});

test("text-only model cannot analyze an image and is not silently replaced", async ({ page }) => {
  const state = await fixture(page);
  await page.keyboard.press("Escape");
  await page.locator('[data-workflow-id="image-to-image"]').click();
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole("button", { name: "Выбрать AI-Gateway-Krea2-portrait.png", exact: true }).click();
  await reopen(page);
  await expect(choice(page).locator('option[value=""]')).toHaveText("Qwen3.8 27B Q6");
  await choice(page).selectOption("large-text");
  await expect(choice(page)).toHaveValue("large-text");
  await expect(page.locator("#prompt-assistant-model-status")).toContainText("не поддерживает изображения");
  await expect(page.locator("#prompt-assistant-improve")).toBeDisabled();
  await choice(page).selectOption("vision");
  await expect(page.locator("#prompt-assistant-model-status")).toBeHidden();
  await expect(page.locator("#prompt-assistant-improve")).toBeEnabled();
  await choice(page).selectOption("qwen4-35b-a3b-q6");
  await expect(choice(page).locator('option:checked')).toHaveText("Qwen4 35B A3B Uncensored Q6");
  await page.locator("#prompt-assistant-improve").click();
  await expect.poll(() => state.body?.get("assistant_model")).toBe("qwen4-35b-a3b-q6");
  expect(state.body.has("input_image")).toBe(true);
});

test("legacy mode has no alternative model selector", async ({ page }) => {
  await page.goto("/preview/generate"); await settlePage(page);
  await page.locator("#prompt-assistant-open").click();
  await page.locator("#prompt-assistant-options > summary").click();
  await expect(page.locator("#prompt-assistant-model-field")).toBeVisible();
  await expect(choice(page).locator("option")).toHaveCount(1);
  await expect(choice(page).locator('option[value=""]')).toHaveText("Gemma 4 e4b");
  await expect(choice(page)).toHaveValue("");
});
