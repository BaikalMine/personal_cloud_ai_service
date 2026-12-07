const { test, expect } = require("@playwright/test");
const { settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

test("Krea2 character dataset submits a scene range without a custom prompt", async ({ page }) => {
  let preflight, launch, draftWrite = false;
  page.on("request", request => {
    if (new URL(request.url()).pathname === "/generate/draft" && request.method() === "POST") {
      draftWrite = true;
    }
  });
  await page.route("**/generate/preflight", route => {
    preflight = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.route("**/generate/batches", route => {
    if (route.request().method() !== "POST") return route.continue();
    launch = new URLSearchParams(route.request().postData());
    return route.fulfill({ status: 400, json: { error: "UI fixture only" } });
  });
  await page.goto("/preview/generate");
  await settlePage(page);
  await expect(page.locator('[name="batch_mode"][value="character_dataset"]')).toHaveCount(0);
  await page.locator(".studio-heading").getByRole("link", { name: "Датасет персонажа" }).click();
  await expect(page).toHaveURL(/\/character-dataset$/);
  await expect(page.getByRole("heading", { name: "Датасет персонажа", exact: true })).toBeVisible();
  const error = page.locator("#generation-batch-error");
  await expect(error).toContainText("основное фото");
  await expect(page.getByRole("group", { name: "Что создать" })).toBeHidden();
  await expect(page.locator("#generation-batch-scene-pack")).toBeVisible();
  await expect(page.locator("#generation-batch-scene-pack option")).toHaveCount(6);
  await expect(page.locator("#generation-dataset-range")).toHaveText("Сцен в серии: 24. В этот запуск: сцены 1–4.");
  await expect(page.locator("#positive-prompt")).not.toHaveAttribute("required", "");
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole("button", { name: "Выбрать AI-Gateway-Krea2-product.png", exact: true }).click();
  await expect(page.locator('[data-image-slot="3"]')).toBeHidden();
  await page.locator("#generation-batch-count").fill("4");
  await page.locator("#generation-batch-scene-start").fill("22");
  await expect(error).toContainText("24 кадр");
  await page.locator("#generation-batch-scene-start").fill("21");
  await expect(error).toBeHidden();
  await expect(page.locator("#generation-dataset-range")).toHaveText("Сцен в серии: 24. В этот запуск: сцены 21–24.");
  await assertNoViewportOverflow(page);
  await page.getByRole("button", { name: "Создать датасет", exact: true }).click();
  await expect.poll(() => !!launch, { timeout: 14_000 }).toBe(true);
  for (const body of [preflight, launch]) {
    expect(body.get("batch_mode")).toBe("character_dataset");
    expect(body.get("batch_scene_pack")).toBe("core24");
    expect(body.get("batch_scene_start")).toBe("21");
    expect(body.get("positive_prompt")).toBe("");
  }
  expect(preflight.get("input_image")).toBeTruthy();
  expect(launch.get("input_image")).toBeTruthy();
  expect(draftWrite).toBe(false);
});

test("dataset assistant proposes a shared direction and applies it explicitly", async ({ page }) => {
  let request;
  const prompt = "Keep natural skin texture and consistent color rendering across the selected scenes.";
  await page.route("**/generate/prompt-assistant/jobs", route => {
    request = new URLSearchParams(route.request().postData());
    const id = request.get("request_id");
    return route.fulfill({ status: 202, json: { id, state: "completed", context: request.get("context"), original: request.get("prompt"),
      expires_at: new Date(Date.now() + 3600000).toISOString(), result: { prompt, references: [], correlation_id: id, model: "local-test" } } });
  });
  await page.route("**/generate/prompt-assistant/decision", route => route.fulfill({ json: { decision: "applied" } }));
  await page.goto("/character-dataset");
  await settlePage(page);
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole("button", { name: "Выбрать AI-Gateway-Krea2-product.png", exact: true }).click();
  await page.locator("#generation-batch-scene-start").fill("21");
  await page.locator("#negative-prompt").fill("color banding");
  await page.getByRole("button", { name: "Дополнить серию" }).click();
  const dialog = page.getByRole("dialog", { name: "Дополнение к серии" });
  await expect(dialog).toContainText("Фото не отправляются ассистенту");
  await dialog.getByRole("button", { name: "Подготовить вариант" }).click();
  await expect(dialog.getByLabel("Вариант текста")).toHaveValue(prompt);
  expect(Object.fromEntries(request)).toMatchObject({ template_id: "image-to-image", assistant_template: "character-dataset",
    batch_mode: "character_dataset", batch_scene_pack: "core24", batch_scene_start: "21", batch_count: "4", prompt: "" });
  expect(request.has("input_image")).toBe(false);
  expect(request.has("negative_prompt")).toBe(false);
  await expect(page.locator("#positive-prompt")).toHaveValue("");
  await dialog.getByRole("button", { name: "Применить", exact: true }).click();
  await expect(page.locator("#positive-prompt")).toHaveValue(prompt);
  await expect(page.locator("#negative-prompt")).toHaveValue("color banding");
});

test("an account without access does not have a dataset entry", async ({ page }) => {
  await page.goto("/preview/generate?dataset_access=denied");
  await expect(page.locator('a[href="/character-dataset"]')).toHaveCount(0);
  const response = await page.goto("/character-dataset?dataset_access=denied");
  expect(response.status()).toBe(403);
});

test("edits one scene with the assistant and keeps other fields separate", async ({ page }) => {
  let request, preflight, launch;
  const rewritten = "A quiet outdoor portrait, with the original close framing.";
  const manual = "Three-quarter portrait in soft side light.";
  await page.route("**/generate/prompt-assistant/jobs", route => {
    request = new URLSearchParams(route.request().postData());
    const id = request.get("request_id");
    return route.fulfill({ status: 202, json: { id, state: "completed", context: request.get("context"), original: request.get("prompt"),
      expires_at: new Date(Date.now() + 3600000).toISOString(), result: { prompt: rewritten, references: [], correlation_id: id } } });
  });
  await page.route("**/generate/prompt-assistant/decision", route => route.fulfill({ json: { decision: "applied" } }));
  await page.route("**/generate/preflight", route => {
    preflight = new URLSearchParams(route.request().postData());
    return route.fulfill({ json: { ok: true, checks: [] } });
  });
  await page.route("**/generate/batches", route => {
    if (route.request().method() !== "POST") return route.continue();
    launch = new URLSearchParams(route.request().postData());
    return route.fulfill({ status: 400, json: { error: "UI fixture only" } });
  });
  await page.goto("/character-dataset");
  await settlePage(page);
  await page.locator("#generation-batch-scene-start").fill("21");
  await page.locator("#positive-prompt").fill("Keep muted colors in all scenes.");
  await page.locator("#dataset-scene-editor summary").click();
  const selection = page.getByLabel("Сцена для правки"), description = page.getByLabel("Описание сцены", { exact: true });
  await expect(selection.locator("option")).toHaveCount(4);
  await expect(selection).toHaveValue("21");
  const original = await description.inputValue();
  expect(original.length).toBeGreaterThan(15);
  await page.getByRole("button", { name: "Изменить с ассистентом" }).click();
  const dialog = page.getByRole("dialog", { name: "Изменить сцену 21" });
  await dialog.getByLabel("Что изменить в сцене").fill("Перенеси сцену на улицу");
  await dialog.getByRole("button", { name: "Подготовить вариант" }).click();
  await expect(dialog.getByLabel("Вариант текста")).toHaveValue(rewritten);
  expect(Object.fromEntries(request)).toMatchObject({ assistant_template: "character-dataset-scene", batch_scene_pack: "core24",
    dataset_scene_number: "21", dataset_scene_instruction: "Перенеси сцену на улицу", prompt: original });
  expect(request.has("input_image")).toBe(false);
  await expect(description).toHaveValue(original);
  await dialog.getByRole("button", { name: "Применить", exact: true }).click();
  await expect(description).toHaveValue(rewritten);
  await expect(page.locator("#positive-prompt")).toHaveValue("Keep muted colors in all scenes.");
  await selection.selectOption("22");
  const secondOriginal = await description.inputValue();
  await description.fill(manual);
  await page.getByRole("button", { name: "Восстановить описание сцены" }).click();
  await expect(description).toHaveValue(secondOriginal);
  await description.fill(manual);
  await selection.selectOption("23");
  await expect(description).not.toHaveValue(manual);
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole("button", { name: "Выбрать AI-Gateway-Krea2-product.png", exact: true }).click();
  await assertNoViewportOverflow(page);
  await page.getByRole("button", { name: "Создать датасет", exact: true }).click();
  await expect.poll(() => !!launch, { timeout: 14_000 }).toBe(true);
  for (const body of [preflight, launch]) {
    expect(JSON.parse(body.get("batch_scene_overrides"))).toEqual([{ number: 21, text: rewritten }, { number: 22, text: manual }]);
    expect(body.get("assistant_applied")).toBe("false");
    expect(body.get("positive_prompt")).toBe("Keep muted colors in all scenes.");
  }
});
