const { test, expect } = require("@playwright/test");
const { settlePage, assertNoViewportOverflow, openStudioOptions, closeStudioOptions } = require("./helpers.cjs");

const deferred = () => { let resolve; const promise = new Promise(done => { resolve = done; }); return { promise, resolve }; };
const prompt = page => page.locator("#positive-prompt");
const status = page => page.locator("#generation-draft-status");
const readDraft = async context => {
  const response = await context.request.get("/generate/draft");
  expect(response.ok()).toBe(true);
  return (await response.json()).draft;
};
const open = async page => {
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect(status(page)).not.toHaveText("Загружаем...");
  await prompt(page).click();
};
const save = async page => {
  await openStudioOptions(page, "saving");
  await page.locator("#generation-draft-save").click();
  await expect(status(page)).toHaveText("Сохранено");
  await closeStudioOptions(page, { mobileOnly: true });
};

test.beforeEach(async ({ page }) => {
  page.__lifecycleErrors = [];
  page.on("pageerror", error => page.__lifecycleErrors.push(error.message));
});
test.afterEach(async ({ page }) => { expect(page.__lifecycleErrors).toEqual([]); });

test("confirmed reset waits for a pending autosave and leaves no draft", async ({ page, context }) => {
  const gate = deferred(), started = deferred();
  try {
    await open(page);
    await prompt(page).fill("Already saved");
    await save(page);
    await closeStudioOptions(page);
    await page.route("**/generate/draft", async route => {
      if (route.request().method() === "POST") {
        started.resolve();
        await gate.promise;
      }
      await route.continue();
    });
    await prompt(page).fill("Autosave racing reset");
    await openStudioOptions(page, "saving");
    await started.promise;
    await expect(status(page)).toHaveText("Сохраняем настройки и материалы...");
    const reset = page.locator("#generation-draft-delete");
    await expect(reset).toBeEnabled();
    const dialogReady = page.waitForEvent("dialog");
    const clicking = reset.click();
    const dialog = await dialogReady;
    expect(dialog.type()).toBe("confirm");
    await dialog.accept();
    await clicking;
    gate.resolve();
    await expect(status(page)).toHaveText("Нет сохранённого черновика");
    expect(await readDraft(context)).toBeNull();
    await expect(prompt(page)).toHaveValue("");
  } finally { gate.resolve(); }
});

for (const action of ["reload", "close"]) {
  test(`cancelled native ${action} keeps edits made during an unfinished autosave`, async ({ page, context }) => {
    const gate = deferred(), started = deferred();
    let held = false;
    try {
      await open(page);
      await page.evaluate(() => { window.lifecycleDocument = "original"; });
      await page.route("**/generate/draft", async route => {
        if (route.request().method() === "POST" && !held) {
          held = true; started.resolve(); await gate.promise;
        }
        await route.continue();
      });
      await prompt(page).fill("First in-flight save");
      await started.promise;
      await prompt(page).fill("Latest edit must remain on the page");
      const dialogReady = page.waitForEvent("dialog");
      const leaving = action === "reload" ? page.reload().catch(error => error) : page.close({ runBeforeUnload: true });
      const dialog = await dialogReady;
      expect(dialog.type()).toBe("beforeunload");
      await dialog.dismiss();
      const result = await leaving;
      if (action === "reload") expect(result).toBeInstanceOf(Error);
      expect(page.isClosed()).toBe(false);
      expect(await page.evaluate(() => window.lifecycleDocument)).toBe("original");
      await expect(prompt(page)).toHaveValue("Latest edit must remain on the page");
      gate.resolve();
      await expect(status(page)).toHaveText("Сохранено");
      expect((await readDraft(context)).values.positive_prompt).toBe("Latest edit must remain on the page");
      const unexpectedDialogs = [];
      page.on("dialog", async dialog => { unexpectedDialogs.push(dialog.type()); await dialog.dismiss(); });
      await page.reload(); await settlePage(page);
      await expect(prompt(page)).toHaveValue("Latest edit must remain on the page");
      expect(unexpectedDialogs).toEqual([]);
    } finally { gate.resolve(); }
  });
}

test("confirmed native reload after a failed save restores only the last acknowledged version", async ({ page, context }) => {
  await open(page);
  await prompt(page).fill("Last acknowledged version"); await save(page);
  const confirmed = await readDraft(context);
  let failedSaves = 0;
  await page.route("**/generate/draft", route => {
    if (route.request().method() !== "POST") return route.continue();
    failedSaves++;
    return route.fulfill({ status: 503, json: { error: "Draft save unavailable" } });
  });
  await prompt(page).fill("Unacknowledged local version");
  await expect(status(page)).toHaveText("Draft save unavailable");
  const dialogReady = page.waitForEvent("dialog");
  const leaving = page.reload();
  const dialog = await dialogReady;
  expect(dialog.type()).toBe("beforeunload");
  await dialog.accept(); await leaving; await settlePage(page);
  await expect(prompt(page)).toHaveValue("Last acknowledged version");
  expect((await readDraft(context)).revision).toBe(confirmed.revision);
  await expect(status(page)).toHaveText("Сохранено");
  await closeStudioOptions(page, { mobileOnly: true });
  expect(failedSaves).toBe(1);
});

test("native close during initial draft loading can be cancelled without replacing local input", async ({ page, context }) => {
  await open(page);
  await prompt(page).fill("Existing remote work"); await save(page);
  const remote = await readDraft(context), gate = deferred(), started = deferred();
  let held = false;
  try {
    await page.route("**/generate/draft", async route => {
      if (route.request().method() === "GET" && !held) {
        held = true; started.resolve(); await gate.promise;
      }
      await route.continue();
    });
    await page.reload({ waitUntil: "domcontentloaded" });
    await started.promise;
    await prompt(page).click();
    await prompt(page).fill("Typed before the remote draft arrived");
    const dialogReady = page.waitForEvent("dialog");
    await page.close({ runBeforeUnload: true });
    const dialog = await dialogReady;
    expect(dialog.type()).toBe("beforeunload"); await dialog.dismiss();
    expect(page.isClosed()).toBe(false);
    gate.resolve();
    await expect(status(page)).toHaveText("Есть другая сохранённая версия. Выберите, какую оставить.");
    await expect(prompt(page)).toHaveValue("Typed before the remote draft arrived");
    expect((await readDraft(context)).revision).toBe(remote.revision);
    await openStudioOptions(page, "saving");
    await page.locator("#generation-draft-local").click();
    await expect(status(page)).toHaveText("Сохранено");
    expect((await readDraft(context)).values.positive_prompt).toBe("Typed before the remote draft arrived");
    await assertNoViewportOverflow(page, "draft load conflict recovery");
  } finally { gate.resolve(); }
});

test("return before the next page finishes loading preserves the saved draft and page lifecycle", async ({ page, context }) => {
  const imageGate = deferred(), imageStarted = deferred();
  try {
    await page.route("**/lifecycle-pending-image.png", async route => {
      imageStarted.resolve(); await imageGate.promise;
      await route.fulfill({ status: 204 });
    });
    await page.route("**/account/profile", async route => {
      const response = await context.request.get("/account/profile");
      const body = (await response.text()).replace("</body>", '<img src="/lifecycle-pending-image.png" alt="" width="1" height="1"></body>');
      await route.fulfill({ response, body });
    });
    await open(page);
    await prompt(page).fill("Saved before an interrupted destination load");
    await page.locator("[data-account-toggle]").click();
    await page.locator('#workspace-account a[href="/account/profile"]').click({ noWaitAfter: true });
    await page.waitForURL("**/account/profile", { waitUntil: "domcontentloaded" });
    await imageStarted.promise;
    expect(await page.evaluate(() => document.readyState)).toBe("interactive");
    await page.goto("/preview/generate"); await settlePage(page);
    await expect(prompt(page)).toHaveValue("Saved before an interrupted destination load");
    expect((await readDraft(context)).values.positive_prompt).toBe("Saved before an interrupted destination load");
    imageGate.resolve();
    await assertNoViewportOverflow(page, "early navigation return");
  } finally { imageGate.resolve(); }
});
