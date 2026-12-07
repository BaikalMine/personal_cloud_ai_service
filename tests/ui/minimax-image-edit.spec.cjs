const { test, expect } = require("@playwright/test");
const { chooseWorkflow, closeStudioOptions, installPreviewClock, openStudioOptions, settlePage } = require("./helpers.cjs");

test("Create submits preserved proportions and opens the finished MiniMax edit with its curtain", async ({ page }) => {
  const submissions = [];
  const jobID = "minimax-edit-test-job";
  const asset = "/generate/draft/asset?id=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
  const svg = '<svg xmlns="http://www.w3.org/2000/svg" width="1760" height="2336"><rect width="100%" height="100%" fill="#246bce"/></svg>';
  const job = { job_id: jobID, state: "completed", template_id: "image-to-image",
    workflow_id: "minimax-h3-image-edit", created_at: "2026-09-01T07:10:00Z",
    media: [{ url: "/minimax-edited.svg", filename: "synthetic-edited.png", media_type: "image" }] };
  await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
  let initialHistoryStarted = false;
  let releaseInitialHistory;
  const initialHistory = new Promise(resolve => { releaseInitialHistory = resolve; });
  page.once("close", releaseInitialHistory);
  await page.route("**/generate/jobs", async route => {
    if (submissions.length) return route.fulfill({ json: { jobs: [job], revision: 2 } });
    initialHistoryStarted = true;
    await initialHistory;
    await route.fulfill({ json: { jobs: [], revision: 1 } }).catch(() => {});
  });
  await page.route("**/generate/batches", route => route.fulfill({ json: { batches: [] } }));
  await page.route("**/generate/jobs/comparison?**", route => route.fulfill({ json: { available: true, original: { url: asset } } }));
  await page.route("**/minimax-edited.svg", route => route.fulfill({ contentType: "image/svg+xml", body: svg }));
  await page.route(`**${asset}`, route => route.fulfill({ contentType: "image/svg+xml", body: svg.replace("#246bce", "#39a89b") }));
  await page.route("**/generate/run", async route => {
    const fields = new URLSearchParams(route.request().postData());
    submissions.push(fields);
    await route.fulfill({ json: { kind: "single", state: "completed", request_id: fields.get("client_request_id"), job_id: jobID, job } });
  });
  await installPreviewClock(page);
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect.poll(() => initialHistoryStarted).toBe(true);
  await page.locator('[data-workflow-id="image-to-image"]').click();
  await chooseWorkflow(page, "minimax-h3-image-edit");
  await expect(page.locator("#generation-preserve-original-size")).toBeChecked();
  const png = await page.evaluate(() => {
    const canvas = document.createElement("canvas");
    canvas.width = 960;
    canvas.height = 1280;
    const ctx = canvas.getContext("2d");
    ctx.fillStyle = "#39a89b";
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    return canvas.toDataURL().split(",")[1];
  });
  await page.locator("#source-image").setInputFiles({
    name: "synthetic-portrait.png", mimeType: "image/png", buffer: Buffer.from(png, "base64"),
  });
  await expect(page.locator("#generation-width")).toHaveValue("1760");
  await expect(page.locator("#generation-height")).toHaveValue("2336");
  await page.locator("#positive-prompt").fill("Make the teal rectangle blue.");
  await page.locator("#generation-submit").click();

  const invalid = await page.locator("#generation-form").evaluate(form =>
    [...form.elements].filter(field => field.willValidate && !field.validity.valid)
      .map(field => ({ name: field.name, value: field.value, stepMismatch: field.validity.stepMismatch })));
  expect(invalid).toEqual([]);
  await expect(page.locator("#studio-settings")).toBeHidden();
  await expect.poll(() => submissions.length).toBe(1);
  expect(Object.fromEntries(submissions[0])).toMatchObject({
    template_id: "image-to-image",
    generation_workflow: "minimax-h3-image-edit",
    input_image: "preview/preview-input.png",
    preserve_original_size: "true",
    aspect_ratio: "custom",
    width: "1760",
    height: "2336",
  });
  const result = page.locator("#generation-recent-inspector");
  await expect(result.getByRole("slider")).toBeVisible();
  await expect(result.getByRole("link", { name: /Сохранить/ })).toHaveAttribute("href", "/minimax-edited.svg?download=1");
  await expect(page.locator("#generation-lightbox")).toBeHidden();
  releaseInitialHistory();
});

test("restored 4500 by 6000 photo launches at MiniMax's proportional limit", async ({ page }) => {
  const prompt = "A synthetic oversized reference.";
  const assetURL = "/qa-restored-portrait.svg";
  const asset = { id: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", field: "input_image", name: "synthetic-large.svg",
    value: "preview/restored-large.png", url: assetURL, available: true };
  await page.route("**/generate/draft", route => route.request().method() === "GET"
    ? route.fulfill({ json: { draft: { revision: 3, assets: [asset], values: {
      template_id: "image-to-image", generation_workflow: "minimax-h3-image-edit", model: "minimax:image",
      positive_prompt: prompt, preserve_original_size: "true", aspect_ratio: "custom", width: "4500", height: "6000",
    } } } }) : route.fallback());
  await page.route(`**${assetURL}`, route => route.fulfill({ contentType: "image/svg+xml",
    body: '<svg xmlns="http://www.w3.org/2000/svg" width="4500" height="6000"><rect width="100%" height="100%" fill="#39a89b"/></svg>' }));
  await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
  const submissions = [];
  await page.route("**/generate/run", route => {
    const fields = new URLSearchParams(route.request().postData());
    submissions.push(Object.fromEntries(fields));
    return route.fulfill({ json: { kind: "single", state: "queued", request_id: fields.get("client_request_id"), job_id: "minimax-draft-test-job" } });
  });
  await installPreviewClock(page);
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect(page.locator("#positive-prompt")).toHaveValue(prompt);
  await expect(page.getByText("Восстановлено из черновика")).toBeVisible();
  await expect(page.locator("#generation-width")).toHaveValue("2496");
  await expect(page.locator("#generation-height")).toHaveValue("3328");
  await openStudioOptions(page, "size");
  await expect(page.locator("#generation-preserve-original-size")).toBeChecked();
  await expect(page.locator("#generation-original-resolution")).toContainText("Кадр MiniMax: 2496 × 3328");
  await expect(page.locator("#generation-edit-source-title")).toBeHidden();
  await closeStudioOptions(page);
  await page.locator("#generation-submit").click();
  await expect.poll(() => submissions.length).toBe(1);
  expect(submissions[0]).toMatchObject({
    generation_workflow: "minimax-h3-image-edit", input_image: asset.value,
    preserve_original_size: "true", output_megapixels: "7.92", width: "2496", height: "3328",
  });
  await expect(page.locator("#studio-settings")).toBeHidden();
});
