const fs = require("node:fs");
const path = require("node:path");
const { test, expect } = require("@playwright/test");
const { settlePage, installPreviewClock, assertNoViewportOverflow } = require("./helpers.cjs");

const photo = name => ({ name, mimeType: "image/jpeg", buffer: fs.readFileSync(path.join(__dirname, "../../docs/frontend/prototype/assets/portrait.jpg")) });
async function open(page) {
  page.on("dialog", d => d.type() === "beforeunload" ? d.accept() : d.dismiss());
  await installPreviewClock(page);
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator('[data-workflow-id="image-to-image"]').click();
  await page.locator("#positive-prompt").fill("Preserve the portrait and change the jacket to green.");
}

test("autosave and launch share the pending image upload", async ({ page }, info) => {
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  const uploads = [];
  let runBody;
  await page.route("**/generate/upload/image", route => { uploads.push(route); });
  await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.route("**/generate/run", route => {
    runBody = new URLSearchParams(route.request().postData());
    return route.fulfill({ status: 400, json: { error: "Test launch stopped", state: "error", job_id: "upload-rejected-job-0001", request_id: runBody.get("client_request_id") } });
  });
  await open(page);
  await page.locator("#source-image").setInputFiles(photo("shared.jpg"));
  await expect.poll(() => uploads.length).toBe(1);
  expect(await page.locator("#generation-form").evaluate(form => [...form.elements].filter(control => control.willValidate && !control.validity.valid).map(control => ({ name: control.name, value: control.value, message: control.validationMessage })))).toEqual([]);
  await page.locator("#generation-submit").click();
  await expect(page.locator("#generation-preflight-button")).toBeDisabled();
  expect(runBody).toBeUndefined();
  expect(uploads).toHaveLength(1);
  await uploads[0].fulfill({ json: { name: "shared.jpg", subfolder: "users/preview" } });
  await expect.poll(() => runBody?.get("input_image")).toBe("users/preview/shared.jpg");
  expect(uploads).toHaveLength(1);
  await expect(page.locator("#generation-status")).toContainText("Test launch stopped");
  await assertNoViewportOverflow(page, "upload completion");
  await page.screenshot({ path: info.outputPath("upload-completion.png") });
  expect(errors).toEqual([]);
});

test("late old upload cannot replace the selected file in preflight", async ({ page }) => {
  const uploads = [];
  const bodies = [];
  await page.route("**/generate/upload/image", route => { uploads.push(route); });
  await page.route("**/generate/preflight", route => {
    bodies.push(new URLSearchParams(route.request().postData()));
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await open(page);
  await page.locator("#source-image").setInputFiles(photo("old.jpg"));
  await expect.poll(() => uploads.length).toBe(1);
  await page.locator("#source-image").setInputFiles(photo("new.jpg"));
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => uploads.length).toBe(2);
  await uploads[1].fulfill({ json: { name: "new.jpg", subfolder: "users/preview" } });
  await expect.poll(() => bodies.length).toBe(1);
  await uploads[0].fulfill({ json: { name: "old.jpg", subfolder: "users/preview" } });
  await expect(page.locator('[data-image-slot="1"] [data-image-name]')).toHaveText("new.jpg");
  await page.locator("#generation-preflight-button").click();
  await expect.poll(() => bodies.length).toBe(2);
  await expect(page.locator('[data-image-slot="1"] [data-image-state]')).toHaveText("Загружено в вашу сессию");
  expect(bodies.map(body => body.get("input_image"))).toEqual(["users/preview/new.jpg", "users/preview/new.jpg"]);
  expect(uploads).toHaveLength(2);
});

test("missing media module shows a recoverable error without generation dispatch", async ({ page }, info) => {
  const requests = [];
  await page.route("**/static/generation-media.js?*", route => route.fulfill({ contentType: "application/javascript", body: "" }));
  await page.route(/\/generate\/(run|preflight|upload\/image)$/, route => {
    requests.push(route.request().url());
    return route.fulfill({ status: 500, json: { error: "Unexpected request" } });
  });
  await open(page);
  await page.locator("#source-image").setInputFiles(photo("missing.jpg"));
  await page.locator("#generation-submit").click();
  await expect(page.locator("#generation-preflight-checks")).toContainText("Модуль загрузки недоступен");
  await expect(page.locator("#generation-submit")).toBeEnabled();
  expect(requests).toEqual([]);
  await page.screenshot({ path: info.outputPath("module-unavailable.png") });
});
