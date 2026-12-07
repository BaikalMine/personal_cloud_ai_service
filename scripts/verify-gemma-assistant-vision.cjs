const assert = require("node:assert/strict");
const { randomInt } = require("node:crypto");
const { chromium, expect } = require("@playwright/test");
const { chooseWorkflow } = require("../tests/ui/helpers.cjs");

const base = "http://127.0.0.1:8090";
const login = process.env.GATEWAY_RELEASE_SMOKE_USER;
const password = process.env.RELAY_SMOKE_PASSWORD;
delete process.env.RELAY_SMOKE_PASSWORD;
const run = process.argv.includes("--run");
const model = "huihui_ai/gemma-4-abliterated:31b";
const expectedCode = "ORBIT-" + randomInt(1000, 10000);
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
const terminal = state => ["completed", "failed", "cancelled"].includes(state);

async function verify() {
  assert.ok(login && password, "Missing disposable account credentials");
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, serviceWorkers: "block" });
    const headers = { Origin: base };
    try {
      const auth = await context.request.post(base + "/login", { headers, form: { login, password }, maxRedirects: 0 });
      assert.ok([302, 303].includes(auth.status()), "Disposable login failed");
      let id = "", csrf = "", lastState = "", starts = 0;
      const jobPath = "/generate/prompt-assistant/jobs";
      const jobURL = () => base + jobPath + "?id=" + encodeURIComponent(id);
      await context.route("**/*", route => {
        const request = route.request(), url = new URL(request.url());
        if (url.origin !== base) return route.abort();
        if (request.method() === "GET" || request.method() === "HEAD") {
          return url.pathname === "/generate/draft" ? route.fulfill({ json: { draft: null } }) : route.continue();
        }
        if (run && request.method() === "POST" && url.pathname === "/generate/upload/image") return route.continue();
        if (run && request.method() === "POST" && url.pathname === jobPath && starts === 0) {
          const form = new URLSearchParams(request.postData());
          if (form.get("assistant_model") !== "gemma-31b" || form.get("generation_workflow") !== "minimax-h3-image-edit"
              || !form.get("input_image") || form.get("prompt")?.includes(expectedCode)) return route.abort();
          const requestID = form.get("request_id");
          if (!/^[a-zA-Z0-9_-]{16,64}$/.test(requestID || "")) return route.abort();
          id = requestID; csrf = form.get("csrf"); starts++;
          return route.continue();
        }
        return route.abort();
      });
      const page = await context.newPage();
      page.setDefaultTimeout(10000);
      try {
        assert.equal((await page.goto(base + "/generate")).status(), 200);
        await page.locator('[data-workflow-id="image-to-image"]').click();
        await chooseWorkflow(page, "minimax-h3-image-edit");
        const png = await page.evaluate(code => {
          const canvas = document.createElement("canvas");
          canvas.width = 768; canvas.height = 768;
          const ctx = canvas.getContext("2d");
          ctx.fillStyle = "#fff"; ctx.fillRect(0, 0, 768, 768);
          ctx.fillStyle = "#155ce7"; ctx.fillRect(80, 123, 245, 245);
          ctx.fillStyle = "#e53424"; ctx.beginPath(); ctx.arc(559, 246, 115, 0, 2 * Math.PI); ctx.fill();
          ctx.fillStyle = "#101010"; ctx.textAlign = "center"; ctx.font = "bold 82px sans-serif";
          ctx.fillText(code, 384, 566);
          return canvas.toDataURL().split(",")[1];
        }, expectedCode);
        await page.locator("#source-image").setInputFiles({
          name: "synthetic-vision-card.png", mimeType: "image/png", buffer: Buffer.from(png, "base64"),
        });
        const positive = page.locator("#positive-prompt");
        await positive.fill("Change the blue square to yellow, keep the red circle and the black printed label. Read that label from the attached image and preserve its exact value in the edit prompt.");
        await page.locator("#prompt-assistant-open").click();
        await page.locator("#prompt-assistant-options > summary").click();
        const choice = page.locator("#prompt-assistant-model");
        await expect(choice).toHaveValue("");
        await expect(choice.locator('option[value="gemma-31b"]')).toHaveAttribute("data-vision", "true");
        await choice.selectOption("gemma-31b");
        await expect(page.locator("#prompt-assistant-source-list img")).toHaveCount(1);
        const improve = page.locator("#prompt-assistant-improve");
        await expect(improve).toBeEnabled();
        console.log("Gemma 31B is selectable for MiniMax photo editing with an attached image; Standard remains available.");
        if (!run) return;
        const think = page.locator("#prompt-assistant-think");
        if (await think.isVisible()) await think.uncheck();
        const response = page.waitForResponse(r => new URL(r.url()).pathname === jobPath && r.request().method() === "POST");
        await improve.click();
        const submitted = await response;
        if (submitted.status() !== 202) throw Error("Assistant enqueue returned " + submitted.status() + ": " + (await submitted.text()).slice(0, 500));
        console.log("One Gemma vision job admitted through Gateway.");
        const deadline = Date.now() + 10 * 60000;
        let final;
        while (Date.now() < deadline) {
          const read = await context.request.get(jobURL(), { timeout: 15000 });
          assert.equal(read.status(), 200, "Assistant job status unavailable");
          const job = await read.json();
          assert.equal(job.id, id);
          if (lastState !== job.state) { console.log("Assistant state: " + job.state); lastState = job.state; }
          if (terminal(lastState)) { final = job; break; }
          await sleep(2000);
        }
        assert.equal(final?.state, "completed", final?.status || "Gemma vision test timed out");
        assert.equal(final.result.model, model);
        assert.equal(final.result.references?.length, 1);
        assert.equal(final.result.references[0].inspected, true);
        const recognized = final.result.prompt + " " + final.result.references[0].summary;
        assert.ok(recognized.toUpperCase().includes(expectedCode), "Gemma did not read the random label: " + recognized.slice(0, 700));
        await expect(page.locator("#prompt-assistant-draft")).toHaveValue(final.result.prompt, { timeout: 15000 });
        await expect(page.locator("#prompt-assistant-reference-review")).toBeVisible();
        assert.equal(starts, 1);
        console.log(JSON.stringify({ model, referenceCount: 1, recognized: expectedCode, generatedImage: false }));
      } finally {
        if (id && !terminal(lastState) && csrf) {
          await context.request.post(base + jobPath + "/cancel", { headers, form: { id, csrf }, timeout: 10000 }).catch(() => {});
          const until = Date.now() + 45000;
          while (Date.now() < until) {
            const read = await context.request.get(jobURL(), { timeout: 3000 }).catch(() => null);
            if (read?.ok() && terminal((await read.json()).state)) break;
            await sleep(2500);
          }
        }
      }
    } finally { await context.close(); }
  } finally { await browser.close(); }
}
verify().catch(error => { console.error(error.message); process.exitCode = 1; });
