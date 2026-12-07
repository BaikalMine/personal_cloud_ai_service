const assert = require("node:assert/strict");
const { chromium, expect } = require("@playwright/test");
const { chooseWorkflow, closeStudioOptions, openStudioOptions } = require("../tests/ui/helpers.cjs");

const origin = "http://127.0.0.1:8090";
const login = process.env.GATEWAY_RELEASE_SMOKE_USER;
const password = process.env.RELAY_SMOKE_PASSWORD;
delete process.env.RELAY_SMOKE_PASSWORD;
const jobID = "qa-minimax-curtain-0001";
const input = "preview/synthetic-input.png";
const imageURL = "/qa-minimax-edited.svg";
const originalURL = "/generate/draft/asset?id=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const draftInputURL = "/qa-restored-portrait.svg";
const job = { job_id: jobID, state: "completed", template_id: "image-to-image", workflow_id: "minimax-h3-image-edit",
  model_name: "Synthetic MiniMax", created_at: new Date().toISOString(),
  media: [{ url: imageURL, filename: "qa-minimax-edited.png", media_type: "image" }] };
const svg = (color, width, height) => `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}"><rect width="100%" height="100%" fill="${color}"/></svg>`;

async function verify(browser, viewport) {
  const restore = viewport.width < 600;
  const [width, height] = restore ? ["2496", "3328"] : ["1760", "2336"];
  const prompt = "Change the teal rectangle to blue.";
  const context = await browser.newContext({ viewport, serviceWorkers: "block" });
  try {
    const response = await context.request.post(origin + "/login", { headers: { Origin: origin }, form: { login, password }, maxRedirects: 0 });
    assert.ok([302, 303].includes(response.status()), "Disposable login failed");
    const sent = [];
    let initialReads = 0, freshReads = 0;
    let releaseInitialHistory;
    const initialHistory = new Promise(resolve => { releaseInitialHistory = resolve; });
    await context.route("**/*", async route => {
      const req = route.request(), url = new URL(req.url());
      if (url.origin !== origin) return route.abort();
      // Real production reads render the page; generation, uploads and result reads are synthetic.
      if ([imageURL, "/generate/draft/asset"].includes(url.pathname)) {
        return route.fulfill({ contentType: "image/svg+xml", body: svg(url.pathname === imageURL ? "#246bce" : "#39a89b", width, height) });
      }
      if (url.pathname === draftInputURL) return route.fulfill({ contentType: "image/svg+xml", body: svg("#39a89b", 4500, 6000) });
      if (url.pathname.startsWith("/generate/upload/")) return route.fulfill({ json: { name: "synthetic-input.png", subfolder: "preview" } });
      if (url.pathname === "/generate/preflight") return route.fulfill({ json: { ok: true, checks: [] } });
      if (url.pathname === "/generate/run") {
        const fields = new URLSearchParams(req.postData());
        sent.push(Object.fromEntries(fields));
        return route.fulfill({ json: { kind: "single", state: "completed", request_id: fields.get("client_request_id"), job_id: jobID, job } });
      }
      if (req.method() !== "GET") return route.abort();
      if (url.pathname === "/generate/draft") {
        const draft = restore ? { revision: 3, values: { template_id: "image-to-image", generation_workflow: "minimax-h3-image-edit",
          positive_prompt: prompt, preserve_original_size: "true", aspect_ratio: "custom", width: "4500", height: "6000" },
          assets: [{ id: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", field: "input_image", value: input, available: true,
            name: "synthetic-oversized.svg", url: draftInputURL }] } : null;
        return route.fulfill({ json: { draft } });
      }
      if (url.pathname === "/generate/jobs") {
        if (sent.length) {
          freshReads++;
          return route.fulfill({ json: { jobs: [job], revision: 2 } });
        }
        initialReads++;
        await initialHistory;
        return route.fulfill({ json: { jobs: [], revision: 1 } }).catch(() => {});
      }
      if (url.pathname === "/generate/batches") return route.fulfill({ json: { batches: [] } });
      if (url.pathname === "/generate/jobs/events") return route.fulfill({ status: 204 });
      if (url.pathname === "/generate/jobs/comparison") return route.fulfill({ json: { available: true, original: { url: originalURL } } });
      return route.continue();
    });
    const page = await context.newPage();
    page.once("close", releaseInitialHistory);
    assert.equal((await page.goto(origin + "/generate")).status(), 200);
    await expect.poll(() => initialReads).toBeGreaterThan(0);
    if (restore) {
      await expect(page.getByText("Восстановлено из черновика")).toBeVisible();
      await openStudioOptions(page, "size");
      await expect(page.locator("#generation-edit-source-title")).toBeHidden();
      await expect(page.locator("#generation-original-resolution")).toContainText("Кадр MiniMax: 2496 × 3328");
      await closeStudioOptions(page);
    } else {
      await page.locator('[data-workflow-id="image-to-image"]').click();
      await chooseWorkflow(page, "minimax-h3-image-edit");
      const png = await page.evaluate(() => {
        const canvas = document.createElement("canvas");
        canvas.width = 960; canvas.height = 1280;
        const painter = canvas.getContext("2d");
        painter.fillStyle = "#39a89b"; painter.fillRect(0, 0, canvas.width, canvas.height);
        return canvas.toDataURL().split(",")[1];
      });
      await page.locator("#source-image").setInputFiles({
        name: "synthetic-portrait.png", mimeType: "image/png", buffer: Buffer.from(png, "base64"),
      });
      await page.locator("#positive-prompt").fill(prompt);
    }
    await expect(page.locator("#generation-preserve-original-size")).toBeChecked();
    await expect(page.locator("#generation-width")).toHaveValue(width);
    await expect(page.locator("#generation-height")).toHaveValue(height);
    await page.locator("#generation-submit").click();
    await expect(page.locator("#studio-settings")).toBeHidden();
    const inspector = page.locator("#generation-recent-inspector");
    const curtain = inspector.getByRole("slider");
    await expect(curtain).toBeVisible({ timeout: 12000 }).catch(async error => {
      const status = await page.locator("#generation-result").getAttribute("data-submission-state");
      console.error(JSON.stringify({ viewport: viewport.width, sent: sent.length, initialReads, freshReads, status }));
      throw error;
    });
    await expect(curtain).toHaveAttribute("aria-valuenow", "50");
    await curtain.press("PageUp");
    await expect(curtain).toHaveAttribute("aria-valuenow", "60");
    await expect(inspector.getByRole("link", { name: /Сохранить/ })).toHaveAttribute("href", imageURL + "?download=1");
    await expect(page.locator("#generation-lightbox")).toBeHidden();
    assert.equal(sent.length, 1);
    assert.ok(freshReads > 0);
    releaseInitialHistory();
    for (const [key, expected] of Object.entries({ template_id: "image-to-image", generation_workflow: "minimax-h3-image-edit",
      preserve_original_size: "true", input_image: input, aspect_ratio: "custom", width, height })) {
      assert.equal(sent[0][key], expected, key);
    }
    console.log(`Production UI ${viewport.width}x${viewport.height}: ${restore ? "restored 4500x6000 draft" : "uploaded test image"} sends ${width}x${height}, then opens one result viewer with comparison.`);
  } finally { await context.close(); }
}

(async () => {
  assert.ok(login && password, "Missing disposable smoke credentials");
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    for (const viewport of [{ width: 390, height: 844 }, { width: 1440, height: 900 }]) await verify(browser, viewport);
  } finally { await browser.close(); }
})().catch(error => { console.error(error.message); process.exitCode = 1; });
