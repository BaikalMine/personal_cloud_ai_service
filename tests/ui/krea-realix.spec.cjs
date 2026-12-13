const { test, expect } = require("@playwright/test");
const path = require("node:path");
const { settlePage, chooseWorkflow, openStudioOptions, closeStudioOptions, assertNoViewportOverflow } = require("./helpers.cjs");

test("Realix has isolated controls and one optional prompt reference", async ({ page }, info) => {
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect(page.locator("[name=krea_refine_seed]")).toBeDisabled();
  await chooseWorkflow(page, "krea2-realix-local");
  await expect(page.locator("#generation-output-megapixels")).toHaveValue("4");
  await expect(page.locator("#generation-model")).toHaveValue("krea2:turbo");
  await expect(page.locator(".generation-profile-picker")).toBeHidden();
  await expect(page.locator("#image-source-note")).toContainText("Фото используется только в «Улучшить»");
  await expect(page.locator("#image-source-note")).toBeVisible();
  await openStudioOptions(page, "processing");
  await expect(page.locator("#generation-upscale-sampler")).toHaveValue("euler");
  await expect(page.locator("#generation-auto-denoise")).not.toBeChecked();
  await expect(page.locator("#generation-upscale-denoise")).toHaveValue("0.18");
  const form = page.locator("#generation-form");
  await form.locator("[name=krea_refine_seed]").fill("113");
  await form.locator("[name=krea_realix_trigger]").fill("test_portrait");
  await form.locator("[name=krea_realix_face]").check();
  const values = await form.evaluate(el => Object.fromEntries(new FormData(el)));
  expect(values).toMatchObject({
    generation_workflow: "krea2-realix-local", krea_refine_seed: "113",
    krea_realix_trigger: "test_portrait", krea_realix_face: "true",
  });
  await assertNoViewportOverflow(page, "Realix processing settings");
  await page.screenshot({ path: info.outputPath("realix-processing.png") });
  await closeStudioOptions(page, { mobileOnly: true });
  await chooseWorkflow(page, "photoflow-krea2");
  await expect(page.locator(".generation-profile-picker")).toBeVisible();
  await expect(page.locator("#generation-auto-denoise")).toBeChecked();
  await expect(form.locator("[name=krea_refine_seed]")).toBeDisabled();
  const baseline = await form.evaluate(el => Object.fromEntries(new FormData(el)));
  expect(baseline.generation_workflow).toBe("photoflow-krea2");
  expect(baseline).not.toHaveProperty("krea_refine_seed");
});

test("Realix hands the reference to the existing assistant and waits for approval", async ({ page }) => {
  await page.goto("/preview/generate");
  await settlePage(page);
  await chooseWorkflow(page, "krea2-realix-local");
  await page.locator("#source-image").setInputFiles(path.resolve(__dirname, "../../docs/frontend/prototype/assets/portrait.jpg"));
  await page.locator("#positive-prompt").fill("A neutral editorial portrait.");
  await page.locator("#prompt-assistant-open").click();
  await expect(page.locator("#prompt-assistant-source-list img")).toHaveCount(1);
  const sent = page.waitForRequest(request => /\/generate\/prompt-assistant(?:\/jobs)?$/.test(request.url()) && request.method() === "POST");
  await page.locator("#prompt-assistant-improve").click();
  const fields = new URLSearchParams((await sent).postData());
  expect(fields.get("generation_workflow")).toBe("krea2-realix-local");
  expect(fields.get("template_id")).toBe("text-to-image");
  expect(fields.get("input_image")).toBeTruthy();
  expect(fields.get("image_role_1")).toBe("pose_composition");
  expect(fields.has("input_image_2")).toBe(false);
  await expect(page.locator("#prompt-assistant-apply")).toBeEnabled();
  await expect(page.locator("#positive-prompt")).toHaveValue("A neutral editorial portrait.");
  await page.locator("#prompt-assistant-apply").click();
  await expect(page.locator("#positive-prompt")).not.toHaveValue("A neutral editorial portrait.");
});
