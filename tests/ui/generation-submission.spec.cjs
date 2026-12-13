const { test, expect } = require("@playwright/test");
const { settlePage, installPreviewClock, assertNoViewportOverflow, openStudioOptions, closeStudioOptions } = require("./helpers.cjs");

const jobID = "browser-submission-job-0001", promptID = "browser-submission-prompt-0001", batchID = "browser-submission-batch-0001";
const photo = { filename: "recovered-synthetic.jpg", media_type: "image", url: "/preview/studio-result.jpg" };
const job = (requestID, state = "submitting", extra = {}) => ({ request_id: requestID, kind: "single", job_id: jobID, state, dispatch_waiting: state === "submitting", message: "Задание сохранено на сервере.", ...extra });
const batch = (requestID, state = "queued") => ({ request_id: requestID, kind: "batch", state, batch: {
  batch_id: batchID, state, template_id: "text-to-image", workflow_id: "photoflow-krea2", model_name: "Synthetic Krea2", mode: "seeds",
  total_count: 2, finished_count: state === "partial" ? 2 : 0, completed_count: state === "partial" ? 1 : 0, cancelled_count: state === "partial" ? 1 : 0,
  failed_count: 0, progress_percent: state === "partial" ? 100 : 0, jobs: [], differences: [],
} });
const unknown = requestID => ({ request_id: requestID, state: "unknown", request_closed: false, message: "Ответ о запуске ещё не подтверждён." });
const closed = (requestID, kind = "single") => ({ request_id: requestID, kind, state: "cancelled", request_closed: true, message: "Запрос закрыт до создания задания." });
const result = page => page.locator("#generation-result");
const pointers = page => page.evaluate(() => Object.keys(localStorage)
  .filter(key => key.startsWith("ai-gateway.generation-submission.1.") && !key.endsWith(".terminal") && !key.endsWith(".cancelling"))
  .map(key => JSON.parse(localStorage.getItem(key))));

async function wire(context, handlers) {
  const calls = [];
  await context.route("**/generate/**", async route => {
    const request = route.request(), url = new URL(request.url());
    const operation = ({ "/generate/run": "submit", "/generate/submission": "lookup", "/generate/submission/close": "close", "/generate/status": "status", "/generate/jobs/cancel": "cancel", "/generate/batches/cancel": "cancel" })[url.pathname]
      || (url.pathname === "/generate/batches" && request.method() === "POST" ? "submit" : "");
    if (!operation) return route.fallback();
    const fields = request.method() === "POST" ? new URLSearchParams(request.postData()) : url.searchParams;
    const call = { operation, fields, requestID: fields.get("client_request_id") || fields.get("request_id"), path: url.pathname };
    calls.push(call);
    const reply = await handlers[operation]?.(call, route);
    if (reply === false) return;
    return route.fulfill(reply || { status: 503, json: { error: "Synthetic endpoint unavailable" } });
  });
  return calls;
}

async function open(page, theme = "dark", fillPrompt = true) {
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  page.on("dialog", dialog => dialog.type() === "beforeunload" ? dialog.accept() : dialog.dismiss());
  await installPreviewClock(page);
  await page.addInitScript(value => localStorage.setItem("ai_gateway_theme", value), theme);
  await page.route("**/generate/preflight", route => route.fulfill({ json: { ok: true, checks: [] } }));
  await page.goto("/preview/generate");
  await settlePage(page);
  if (fillPrompt) await page.locator("#positive-prompt").fill("A ceramic teapot in daylight, synthetic UI acceptance input.");
  return errors;
}

test("a completed launch opens the shared viewer and can be reopened", async ({ page, context }) => {
  const historyJob = {
    job_id: jobID, state: "completed", template_id: "text-to-image", model_name: "Synthetic Krea2",
    prompt: "A ceramic teapot in daylight.", message: "Результат сохранён.", retryable: true,
    seed: 42, media: [photo], created_at: "2026-09-01T07:10:00Z",
  };
  let finished = false;
  await page.route("**/generate/jobs", route => route.fulfill({ json: { jobs: finished ? [historyJob] : [], revision: finished ? 2 : 1 } }));
  await page.route("**/generate/batches", route => route.fulfill({ json: { batches: [] } }));
  await wire(context, {
    submit: call => {
      finished = true;
      return { json: job(call.requestID, "completed", { outputs: [photo], job: historyJob }) };
    },
  });
  const errors = await open(page);
  await page.locator("#generation-submit").click();
  const viewer = page.locator("#generation-recent-inspector");
  await expect(viewer).toHaveAttribute("aria-modal", "true");
  await expect(viewer.locator(".generation-single-view img")).toBeVisible();
  await expect(page.locator("#generation-view-result")).toBeVisible();
  await viewer.locator("#generation-recent-close").click();
  await expect(viewer).toBeHidden();
  await page.locator("#generation-view-result").click();
  await expect(viewer).toBeVisible();
  expect(errors).toEqual([]);
});

test("unknown lost response keeps the original identity and previous result until acceptance", async ({ page, context }, info) => {
  let requestID, accepted = false;
  const calls = await wire(context, {
    submit: async (call, route) => { requestID = call.requestID; await route.abort("failed"); return false; },
    lookup: () => accepted ? { json: job(requestID) } : { status: 404, json: unknown(requestID) },
  });
  const errors = await open(page);
  const previous = await page.locator("#generation-output-grid img").getAttribute("src");
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "recovering");
  await expect.poll(() => calls.filter(call => call.operation === "lookup").length).toBeGreaterThan(0);
  await expect(page.locator("#generation-submit")).toBeDisabled();
  await expect(page.locator("#generation-output-grid img")).toHaveAttribute("src", previous);
  await expect(page.locator("#generation-retry")).toHaveText("Проверить состояние");
  await expect(page.locator("#generation-retry")).toBeInViewport();
  await expect(page.locator("#generation-cancel")).toBeInViewport();
  await expect(page.locator("#generation-previous-result")).toBeVisible();
  await expect.poll(() => pointers(page)).toEqual([expect.objectContaining({ requestID, kind: "single" })]);
  expect(JSON.stringify(await pointers(page))).not.toContain("ceramic");
  await assertNoViewportOverflow(page, "ambiguous launch");
  await page.screenshot({ path: info.outputPath("ambiguous-launch-dark.png"), fullPage: true });
  accepted = true;
  await page.locator("#generation-retry").click();
  await expect(page.locator("#generation-result-title")).toHaveText("В очереди Gateway");
  await expect(page.locator("#generation-output-grid img")).toHaveCount(0);
  await expect(page.locator("#generation-previous-result")).toBeHidden();
  await expect(page.locator("#generation-open-task")).toHaveAttribute("href", /generation%3Abrowser-submission-job-0001/);
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
  expect(calls.filter(call => call.operation === "lookup").every(call => call.requestID === requestID)).toBe(true);
  expect(errors).toEqual([]);
});

test("validation rejection waits for request closure and leaves the prior output intact", async ({ page, context }, info) => {
  let requestID, allowClose = false;
  const calls = await wire(context, {
    submit: call => { requestID = call.requestID; return { status: 400, json: { error: "Модель сейчас недоступна. Выберите другую модель." } }; },
    close: () => allowClose ? { json: closed(requestID) } : { status: 503, json: { error: "Проверяем завершение запроса." } },
  });
  await open(page, "light");
  const previous = await page.locator("#generation-output-grid img").getAttribute("src");
  await page.locator("#generation-submit").click();
  await expect.poll(() => calls.filter(call => call.operation === "close").length).toBeGreaterThan(0);
  await expect(page.locator("#generation-submit")).toBeDisabled();
  await expect(page.locator("#generation-output-grid img")).toHaveAttribute("src", previous);
  allowClose = true;
  await page.locator("#generation-retry").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "finished");
  await expect(page.locator("#generation-status")).toContainText("Модель сейчас недоступна");
  await expect(page.locator("#generation-submit")).toBeEnabled();
  await expect(page.locator("#generation-retry")).toHaveText("Повторить");
  await expect.poll(() => pointers(page)).toEqual([]);
  await assertNoViewportOverflow(page, "rejected launch");
  await page.screenshot({ path: info.outputPath("rejected-launch-light.png"), fullPage: true });
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
});

test("ComfyUI outage keeps the job and explains recovery without exposing upstream errors", async ({ page, context }, info) => {
  let requestID, recovered = false;
  const calls = await wire(context, {
    submit: call => { requestID = call.requestID; return { json: job(requestID, "running", { prompt_id: promptID }) }; },
    status: () => ({ status: 502, json: { error: "history returned HTTP 502" } }),
    lookup: () => ({ json: job(requestID, recovered ? "expired" : "running", {
      prompt_id: promptID, message: recovered ? "Задание исчезло из очереди ComfyUI" : "ComfyUI начал выполнение workflow",
    }) }),
  });
  await open(page);
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "recovering", { timeout: 15000 });
  await expect(page.locator("#generation-status")).toContainText("ComfyUI временно недоступен");
  await expect(page.locator("#generation-status")).not.toContainText("history returned");
  await expect.poll(() => pointers(page)).toEqual([expect.objectContaining({ requestID })]);
  await assertNoViewportOverflow(page, "ComfyUI outage");
  await page.screenshot({ path: info.outputPath("comfyui-outage.png"), fullPage: true });
  recovered = true;
  await page.locator("#generation-retry").click();
  await expect(page.locator("#generation-result-title")).toHaveText("Генерация прервана");
  await expect.poll(() => pointers(page)).toEqual([]);
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
});

for (const kind of ["single", "batch"]) test(`lost ${kind} response recovers after reload without another launch`, async ({ page, context }, info) => {
  let requestID, ready = false;
  const calls = await wire(context, {
    submit: async (call, route) => { requestID = call.requestID; await route.abort("failed"); return false; },
    lookup: () => !ready ? { status: 404, json: unknown(requestID) } : { json: kind === "batch" ? batch(requestID) : job(requestID, "completed", { job: { job_id: jobID, media: [photo] } }) },
  });
  await open(page);
  if (kind === "batch") {
    await openStudioOptions(page, "series");
    await page.locator("#generation-batch-enabled").check();
    await page.locator("#generation-batch-count").fill("2");
    await closeStudioOptions(page, { mobileOnly: true });
  }
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "recovering");
  ready = true;
  await page.reload(); await settlePage(page);
  await expect(result(page)).toHaveAttribute("data-submission-state", kind === "batch" ? "batch_accepted" : "finished");
  await expect.poll(() => pointers(page)).toEqual([]);
  await expect(page.locator("#generation-submit")).toBeEnabled();
  if (kind === "single") {
    await expect(page.locator("#generation-output-grid img")).toHaveAttribute("alt", photo.filename);
    await expect.poll(() => page.locator("#generation-output-grid img").evaluate(image => image.naturalWidth)).toBeGreaterThan(0);
  } else await expect(page.locator("#generation-open-task")).toHaveAttribute("href", /generation_batch%3Abrowser-submission-batch-0001/);
  await assertNoViewportOverflow(page, `reloaded ${kind}`);
  await page.screenshot({ path: info.outputPath(`reloaded-${kind}.png`), fullPage: true });
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
  expect(calls.filter(call => call.operation === "lookup").every(call => call.requestID === requestID && call.fields.get("kind") === kind)).toBe(true);
});

test("cancelling an unresolved POST ignores its late accepted response", async ({ page, context }) => {
  let held, requestID;
  const calls = await wire(context, {
    submit: (call, route) => { requestID = call.requestID; held = route; return false; },
    close: () => ({ json: closed(requestID) }),
  });
  await open(page);
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "sending");
  await page.locator("#generation-cancel").click();
  await expect(page.locator("#generation-result-title")).toHaveText("Генерация отменена");
  await held.fulfill({ status: 202, json: job(requestID) }).catch(() => {});
  await page.waitForTimeout(500);
  await expect(page.locator("#generation-result-title")).toHaveText("Генерация отменена");
  await expect.poll(() => pointers(page)).toEqual([]);
  expect(calls.map(call => call.operation)).toEqual(["submit", "close"]);
});

test("pending cancellation survives reload and waits for terminal confirmation", async ({ page, context }) => {
  let requestID, cancellationRequested = false, finish = false;
  const calls = await wire(context, {
    submit: call => { requestID = call.requestID; return { status: 202, json: job(requestID) }; },
    lookup: () => ({ json: job(requestID, cancellationRequested ? "cancelling" : "submitting") }),
    cancel: async (_, route) => {
      cancellationRequested = true;
      if (!finish) { await route.abort("failed"); return false; }
      return { json: { job: { job_id: jobID, request_id: requestID, state: "cancelled" }, cancelled: true } };
    },
  });
  await open(page);
  await page.locator("#generation-submit").click();
  await expect(page.locator("#generation-result-title")).toHaveText("В очереди Gateway");
  await page.locator("#generation-cancel").click();
  await expect.poll(() => cancellationRequested).toBe(true);
  await expect.poll(() => pointers(page)).toEqual([expect.objectContaining({ requestID, cancelling: true })]);
  await expect(page.locator("#generation-submit")).toBeDisabled();
  finish = true;
  await page.reload(); await settlePage(page);
  await expect(page.locator("#generation-result-title")).toHaveText("Генерация отменена");
  await expect.poll(() => pointers(page)).toEqual([]);
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
  expect(calls.filter(call => call.operation === "cancel").every(call => call.fields.get("job_id") === jobID)).toBe(true);
});

test("authentication failure offers sign-in and preserves the pending request", async ({ page, context }, info) => {
  let requestID, authorized = false;
  const denied = { status: 401, json: { error: "Сеанс завершён. Войдите снова, чтобы проверить сохранённое задание; повторный запуск не требуется." } };
  const calls = await wire(context, {
    submit: call => { requestID = call.requestID; return denied; },
    lookup: () => authorized ? { json: job(requestID, "completed", { job: { job_id: jobID, media: [photo] } }) } : denied,
  });
  await open(page, "light");
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "auth_required");
  await expect(page.locator("#generation-login")).toBeVisible();
  await expect(page.locator("#generation-login")).toBeInViewport();
  await expect(page.locator("#generation-login")).toHaveAttribute("href", "/login?next=%2Fpreview%2Fgenerate");
  await expect(page.locator("#generation-submit")).toBeDisabled();
  await page.waitForTimeout(2300);
  expect(calls).toHaveLength(1);
  await assertNoViewportOverflow(page, "sign-in recovery");
  await page.screenshot({ path: info.outputPath("authentication-light.png"), fullPage: true });
  authorized = true;
  await page.locator("#generation-retry").click();
  await expect(page.locator("#generation-result-title")).toHaveText("Готово");
  await expect(page.locator("#generation-login")).toBeHidden();
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
});

test("storage failure blocks POST, keeps parameters and allows an explicit retry after repair", async ({ page, context }, info) => {
  await page.addInitScript(() => {
    window.allowSubmissionStorage = false;
    const original = Storage.prototype.setItem;
    Storage.prototype.setItem = function(key, value) {
      if (key.startsWith("ai-gateway.generation-submission.") && !window.allowSubmissionStorage) throw new DOMException("synthetic quota", "QuotaExceededError");
      return original.call(this, key, value);
    };
  });
  const calls = await wire(context, { submit: call => ({ json: job(call.requestID, "completed", { outputs: [photo] }) }) });
  await open(page);
  const prompt = await page.locator("#positive-prompt").inputValue();
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "storage_error");
  expect(calls).toEqual([]);
  await expect(page.locator("#positive-prompt")).toHaveValue(prompt);
  await expect(page.locator("#generation-retry")).toBeEnabled();
  await assertNoViewportOverflow(page, "blocked browser persistence");
  await page.screenshot({ path: info.outputPath("storage-error-dark.png"), fullPage: true });
  await page.evaluate(() => { window.allowSubmissionStorage = true; });
  await page.locator("#generation-retry").click();
  if (page.viewportSize().width < 900) await page.locator("#studio-configure-tab").click();
  await page.locator("#generation-submit").click();
  await expect(page.locator("#generation-result-title")).toHaveText("Готово");
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
});

test("wrong identity is not rendered and recovered sensitive media keeps its reveal control", async ({ page, context }, info) => {
  let requestID;
  const calls = await wire(context, {
    submit: call => { requestID = call.requestID; return { json: job("foreign-browser-request-0001", "completed", { outputs: [photo] }) }; },
    lookup: () => ({ json: job(requestID, "completed", { job: { job_id: jobID, media: [{ ...photo, sensitive: true }] } }) }),
  });
  await open(page);
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "recovering");
  await expect(page.locator("#generation-output-grid .sensitive-media")).toHaveCount(0);
  await page.locator("#generation-retry").click();
  await expect(page.locator("#generation-result-title")).toHaveText("Готово");
  const preview = page.locator("#generation-output-grid .generation-output-preview");
  await expect(preview.locator(".sensitive-media-cover")).toBeVisible();
  await preview.click();
  await expect(page.locator("#generation-lightbox")).toBeHidden();
  await expect(page.locator("#generation-output-grid .sensitive-media")).toHaveClass(/is-revealed/);
  await preview.click();
  await expect(page.locator("#generation-lightbox")).toBeVisible();
  await page.keyboard.press("Escape");
  await assertNoViewportOverflow(page, "recovered sensitive result");
  await page.screenshot({ path: info.outputPath("recovered-sensitive.png"), fullPage: true });
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
});

test("page lifecycle signals suspend reads and resume the same request without launching", async ({ page, context }) => {
  let requestID;
  const calls = await wire(context, {
    submit: call => { requestID = call.requestID; return { json: job(requestID) }; },
    lookup: () => ({ json: job(requestID) }),
  });
  await open(page);
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "waiting");
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true })));
  const before = calls.length;
  await page.waitForTimeout(2300);
  expect(calls).toHaveLength(before);
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })));
  await expect.poll(() => calls.length).toBeGreaterThan(before);
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
  expect(calls.at(-1).requestID).toBe(requestID);
});

test("an ambiguous batch closes creation before cancelling its bound remaining variants", async ({ page, context }) => {
  let requestID;
  const calls = await wire(context, {
    submit: async (call, route) => { requestID = call.requestID; await route.abort("failed"); return false; },
    close: () => ({ json: batch(requestID, "running") }),
    cancel: () => ({ json: { batch: batch(requestID, "partial").batch, cancelled: false } }),
  });
  await open(page);
  await openStudioOptions(page, "series");
  await page.locator("#generation-batch-enabled").check();
  await page.locator("#generation-batch-count").fill("2");
  await closeStudioOptions(page, { mobileOnly: true });
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "recovering");
  await page.locator("#generation-cancel").click();
  await expect(page.locator("#generation-result-title")).toHaveText("Пакет завершён");
  await expect(page.locator("#generation-submit")).toBeEnabled();
  await expect.poll(() => pointers(page)).toEqual([]);
  expect(calls.map(call => call.operation)).toEqual(["submit", "close", "cancel"]);
  expect(calls.at(-1).fields.get("batch_id")).toBe(batchID);
});

test("WebSocket progress is prompt-scoped and disconnect recovers the retained video without another POST", async ({ page, context }, info) => {
  let requestID, ready = false;
  const sockets = [];
  await page.routeWebSocket("**/ws?gateway_service=comfyui", socket => sockets.push(socket));
  const video = { filename: "recovered-synthetic.mp4", media_type: "video", url: "/preview/task-video.mp4" };
  const running = () => job(requestID, "running", { prompt_id: promptID });
  const calls = await wire(context, {
    submit: call => { requestID = call.requestID; return { json: running() }; },
    status: () => ({ json: ready ? { ...running(), state: "completed" } : running() }),
    lookup: () => ({ json: ready ? job(requestID, "completed", { prompt_id: promptID, job: { job_id: jobID, media: [video] } }) : running() }),
  });
  const errors = await open(page);
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "running");
  await expect.poll(() => sockets.length).toBe(1);
  sockets[0].send(JSON.stringify({ type: "progress", data: { prompt_id: "foreign-prompt", value: 9, max: 10 } }));
  await expect(page.locator("#generation-progressbar")).not.toHaveAttribute("aria-valuenow", "90");
  sockets[0].send(JSON.stringify({ type: "progress", data: { prompt_id: promptID, value: 4, max: 10 } }));
  await expect(page.locator("#generation-progressbar")).toHaveAttribute("aria-valuenow", "40");
  await sockets[0].close({ code: 1000 });
  await expect.poll(() => sockets.length, { timeout: 10000 }).toBeGreaterThan(1);
  await expect.poll(() => calls.filter(call => call.operation === "status").length).toBeGreaterThan(0);
  ready = true;
  await expect(page.locator("#generation-result-title")).toHaveText("Готово", { timeout: 10000 });
  const player = page.locator("#generation-output-grid video");
  await expect(player).toHaveCount(1);
  await expect.poll(() => player.evaluate(element => element.videoWidth)).toBeGreaterThan(0);
  await player.evaluate(element => element.play());
  await expect.poll(() => player.evaluate(element => element.currentTime)).toBeGreaterThan(0);
  await player.evaluate(element => element.pause());
  await result(page).screenshot({ path: info.outputPath("recovered-video.png") });
  await expect.poll(() => pointers(page)).toEqual([]);
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
  expect(calls.filter(call => call.operation === "lookup").length).toBeGreaterThan(0);
  expect(errors).toEqual([]);
});

test("another tab can confirm cancellation without a stale tab resurrecting the request", async ({ page, context }) => {
  let requestID, cancelled = false;
  const calls = await wire(context, {
    submit: call => { requestID = call.requestID; return { json: job(requestID) }; },
    lookup: () => ({ json: job(requestID, cancelled ? "cancelled" : "submitting") }),
    cancel: () => { cancelled = true; return { json: { job: { job_id: jobID, request_id: requestID, state: "cancelled" }, cancelled: true } }; },
  });
  await open(page);
  await page.locator("#generation-submit").click();
  await expect(result(page)).toHaveAttribute("data-submission-state", "waiting");
  const other = await context.newPage();
  await open(other, "dark", false);
  await expect(result(other)).toHaveAttribute("data-submission-state", "waiting");
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true })));
  await other.locator("#generation-cancel").click();
  await expect(other.locator("#generation-result-title")).toHaveText("Генерация отменена");
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })));
  await expect(page.locator("#generation-result-title")).toHaveText("Генерация отменена");
  await expect.poll(() => pointers(page)).toEqual([]);
  await page.reload(); await settlePage(page);
  await expect(page.locator("#generation-submit")).toBeEnabled();
  expect(calls.filter(call => call.operation === "submit")).toHaveLength(1);
  expect(calls.filter(call => call.operation === "cancel").every(call => call.fields.get("job_id") === jobID)).toBe(true);
  await other.close();
});

test("a late draft restores fields without hiding an already recovered job", async ({ page, context }) => {
  const requestID = "browser-delayed-draft-request-0001";
  await page.addInitScript(id => localStorage.setItem(`ai-gateway.generation-submission.1.${id}`, JSON.stringify({
    requestID: id, kind: "single", savedAt: Date.now(),
  })), requestID);
  const calls = await wire(context, { lookup: () => ({ json: job(requestID) }) });
  let draftRoute;
  await page.route("**/generate/draft", route => { draftRoute = route; });
  await installPreviewClock(page);
  await page.goto("/preview/generate");
  await expect(result(page)).toHaveAttribute("data-submission-state", "waiting");
  await expect.poll(() => Boolean(draftRoute)).toBe(true);
  await draftRoute.fulfill({ json: { draft: {
    revision: 4, values: { template_id: "text-to-image", generation_workflow: "photoflow-krea2", positive_prompt: "Late saved draft", draft_step: "2" }, assets: [],
  } } });
  await settlePage(page);
  await expect(page.locator("#positive-prompt")).toHaveValue("Late saved draft");
  await expect(page.locator("#generation-cancel")).toBeVisible();
  await expect(result(page)).toHaveAttribute("data-submission-state", "waiting");
  if (page.viewportSize().width < 900) {
    await page.locator("#studio-configure-tab").click();
    await expect(page.locator("#positive-prompt")).toBeVisible();
  }
  expect(calls.every(call => call.operation === "lookup")).toBe(true);
});
