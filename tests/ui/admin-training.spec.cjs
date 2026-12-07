const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { installPreviewClock, settlePage, assertNoViewportOverflow } = require("./helpers.cjs");
const row = (page, id) => page.locator(`[data-training-id="admin-preview-training-${id}"]`);
async function filters(page) {
  const panel = page.locator("[data-training-filters]");
  if (!(await panel.evaluate(node => node.open))) await panel.locator("summary").click();
}
async function open(page, suffix = "") {
  await installPreviewClock(page);
  await page.goto("/preview/admin-lora-training" + suffix);
  await settlePage(page);
  await expect(page.locator("[data-training-page]")).toHaveAttribute("data-training-state", "ready");
  if (await row(page, "01").count()) await expect(row(page, "01").locator("[data-training-gpu]")).toContainText("позиция 2");
}
for (const theme of ["light", "dark"]) {
  test("training " + theme + " hierarchy, queue, artifacts and keyboard", async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: theme }); await open(page);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Обучение LoRA");
    await expect(page.locator("[data-training-id]")).toHaveCount(6);
    await expect(page.locator(".training-admin-summary")).toContainText("312");
    await expect(row(page, "00").getByRole("progressbar")).toHaveAttribute("value", "61");
    await expect(row(page, "01").getByRole("progressbar")).toHaveCount(0);
    await expect(row(page, "02").getByRole("progressbar")).toHaveCount(0);
    await expect(row(page, "03").locator(".training-admin-artifact")).toContainText("156");
    await expect(row(page, "04")).toContainText("аккаунт удалён");
    await expect(page.getByRole("link", { name: "Создать обучение" })).toHaveAttribute("href", "/train-lora?new=1");
    await assertNoViewportOverflow(page, "training " + theme);
    const a11y = await new AxeBuilder({ page }).include("main").analyze();
    expect(a11y.violations.filter(v => ["serious", "critical"].includes(v.impact))).toEqual([]);
    await page.screenshot({ path: info.outputPath("training-" + theme + ".png"), fullPage: true });
    if ((process.env.PLAYWRIGHT_BROWSER || "chromium") === "chromium") await expect(page).toHaveScreenshot("training-" + theme + ".png", { fullPage: true, stylePath: require("node:path").join(__dirname, "visual-stability.css") });
    const summary = row(page, "02").locator("summary"); await summary.focus(); await page.keyboard.press("Enter");
    await expect(row(page, "02").locator(".training-admin-diagnostic")).toBeVisible();
    await expect(summary).toBeFocused();
    await page.getByRole("link", { name: "Обновить запуски" }).click();
    await expect(row(page, "02").locator("details")).toHaveAttribute("open", "");
    await expect(page.getByRole("link", { name: "Обновить запуски" })).toBeFocused();
    await page.locator('[data-training-detail="profiles"] > summary').click();
    await expect(page.locator(".training-admin-profile-list article")).toHaveCount(2);
    await assertNoViewportOverflow(page, "training details " + theme);
    const wrapped = await page.locator(".training-admin-actions .action-button").evaluateAll(buttons => buttons.flatMap(button => {
      const nodes = document.createTreeWalker(button, NodeFilter.SHOW_TEXT), broken = []; let node;
      while ((node = nodes.nextNode())) {
        if (!node.textContent.trim()) continue;
        const range = document.createRange(); range.selectNodeContents(node);
        if ([...range.getClientRects()].filter(rect => rect.width > 0).length > 1) broken.push(node.textContent.trim());
      }
      return broken;
    }));
    expect(wrapped).toEqual([]);
    await page.screenshot({ path: info.outputPath("training-details-" + theme + ".png"), fullPage: true });
  });
}
test("training filters, pagination, empty results and entry to editor", async ({ page }) => {
  await open(page);
  await filters(page);
  await page.getByLabel("Поиск", { exact: true }).fill("anna");
  await page.getByLabel("Состояние", { exact: true }).selectOption("active");
  await page.getByLabel("Семейство", { exact: true }).selectOption("flux2-klein");
  await page.getByRole("button", { name: "Найти", exact: true }).click();
  await expect(page.locator("[data-training-id]")).toHaveCount(1);
  await expect(row(page, "01")).toBeVisible(); await page.reload();
  await expect(page.getByLabel("Поиск", { exact: true })).toHaveValue("anna");
  await page.getByRole("link", { name: "Сбросить фильтры" }).click();
  await expect(page.locator("[data-training-id]")).toHaveCount(6);
  await page.goto("/preview/admin-lora-training?scenario=pages&sort=oldest");
  await expect(page.locator("[data-training-id]")).toHaveCount(25);
  await page.getByRole("link", { name: "Далее", exact: true }).click();
  await expect(page.locator("[data-training-id]")).toHaveCount(6);
  await expect(page.locator(".training-admin-list-head")).toContainText("26–31 из 31");
  await page.getByRole("link", { name: "Назад", exact: true }).click();
  await expect(page.locator("[data-training-id]")).toHaveCount(25);
  await filters(page);
  await page.getByLabel("Поиск", { exact: true }).fill("no-such-training");
  await page.getByRole("button", { name: "Найти", exact: true }).click();
  await expect(page.getByText("Нет запусков по выбранным фильтрам.")).toBeVisible();
  await page.getByRole("link", { name: "Создать обучение" }).click();
  await expect(page).toHaveURL(url => url.pathname === "/train-lora" && url.searchParams.get("new") === "1");
  await expect(page.locator("[data-lora-training-form]")).toHaveCount(1);
});
test("training pending refresh preserves native confirmation and only accepted POST writes", async ({ page }) => {
  await open(page, "?state=active");
  let release, waiting = false; const writes = [];
  await page.route("**/admin/lora-training/overview**", async route => {
    const response = await route.fetch(); waiting = true;
    await new Promise(resolve => { release = resolve; }); await route.fulfill({ response });
  });
  page.on("request", r => { if (r.method() === "POST") writes.push(r); });
  await page.getByRole("link", { name: "Обновить запуски" }).click();
  await expect.poll(() => waiting).toBe(true);
  const cancel = row(page, "00").getByRole("button", { name: "Отменить", exact: true });
  await cancel.evaluate(node => { window.originalTrainingSubmitter = node; });
  await cancel.click();
  const dialog = page.getByRole("dialog"); await expect(dialog).toBeVisible();
  release(); await expect(page.locator("[data-training-page]")).toHaveAttribute("data-training-state", "deferred");
  expect(await cancel.evaluate(node => node === window.originalTrainingSubmitter && node.isConnected)).toBe(true);
  await page.keyboard.press("Escape"); await expect(dialog).not.toBeVisible(); await expect(cancel).toBeFocused();
  expect(writes).toHaveLength(0); await page.unroute("**/admin/lora-training/overview**");
  await cancel.click(); await dialog.getByRole("button", { name: "Подтвердить", exact: true }).click();
  await expect(page.getByText("Отмена задания запрошена.")).toBeVisible();
  expect(writes).toHaveLength(1); expect(writes[0].postData()).toBe("csrf=preview"); expect(writes[0].url()).toContain("state=active");
});
test("training offline keeps data, revoked access clears it, GPU failure removes positions", async ({ page }) => {
  await open(page);
  await page.route("**/admin/lora-training/gpu?**", route => route.fulfill({ status: 503, body: "offline" }));
  await page.route("**/admin/lora-training/overview**", route => route.fulfill({ status: 503, body: "offline" }));
  await page.getByRole("link", { name: "Обновить запуски" }).click();
  await expect(page.locator("[data-training-error]")).toContainText("последний полученный снимок");
  await expect(row(page, "01").locator("[data-training-gpu]")).not.toContainText("позиция");
  await expect(page.locator("[data-training-id]")).toHaveCount(6);
  await page.unroute("**/admin/lora-training/overview**");
  await page.route("**/admin/lora-training/overview**", route => route.fulfill({ status: 403, body: "denied" }));
  await page.getByRole("link", { name: "Обновить запуски" }).click();
  await expect(page.locator("[data-training-snapshot]")).toBeEmpty();
  await expect(page.getByRole("link", { name: "Войти", exact: true })).toBeVisible();
  await expect(page.getByLabel("Поиск", { exact: true })).toBeDisabled();
});
test("training agent outage, empty history and long diagnostics fit", async ({ page }, info) => {
  await open(page, "?scenario=agent-offline");
  await expect(page.getByText("Локальный агент обучения не отвечает.", { exact: false })).toBeVisible();
  await page.locator('[data-training-detail="profiles"] > summary').click();
  await expect(page.getByText("Агент не вернул профили.", { exact: false })).toBeVisible();
  await page.goto("/preview/admin-lora-training?scenario=empty");
  await expect(page.getByText("Заданий обучения пока нет.")).toBeVisible();
  for (const width of [320, 640, 1280]) {
    if (info.project.name !== "desktop-1440") continue;
    await page.setViewportSize({ width, height: 900 }); await page.goto("/preview/admin-lora-training?scenario=long");
    await row(page, "02").locator("summary").click();
    await assertNoViewportOverflow(page, "training long " + width);
    await page.screenshot({ path: info.outputPath("training-long-" + width + ".png"), fullPage: true });
  }
});

test("training download and confirmed deletion retain the selected history", async ({ page }) => {
  await open(page, "?state=completed&sort=oldest");
  const download = page.waitForEvent("download");
  await row(page, "03").getByRole("link", { name: "Скачать", exact: true }).click();
  expect((await download).suggestedFilename()).toBe("preview-artifact.txt");
  await row(page, "03").getByRole("button", { name: "Удалить", exact: true }).click();
  await expect(page.getByRole("dialog")).toContainText("без возможности восстановления");
  await page.getByRole("dialog").getByRole("button", { name: "Подтвердить", exact: true }).click();
  await expect(page.getByText("LoRA и запись задания удалены.")).toBeVisible();
  await expect(page.getByLabel("Состояние", { exact: true })).toHaveValue("completed");
  await expect(page.getByLabel("Порядок", { exact: true })).toHaveValue("oldest");
});

test("training access loss during confirmation removes private dialog and rows", async ({ page }) => {
  await open(page); let release;
  await page.route("**/admin/lora-training/overview**", async route => {
    await new Promise(resolve => { release = resolve; }); await route.fulfill({ status: 403, body: "denied" });
  });
  await page.getByRole("link", { name: "Обновить запуски" }).click(); await expect.poll(() => Boolean(release)).toBe(true);
  await row(page, "00").getByRole("button", { name: "Отменить", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeVisible(); release();
  await expect(page.getByRole("dialog")).not.toBeVisible();
  await expect(page.locator(".confirm-dialog__body p")).toBeEmpty();
  await expect(page.locator("[data-training-snapshot]")).toBeEmpty();
  await expect(page.getByRole("link", { name: "Войти", exact: true })).toBeFocused();
});

test("training native filters and actions remain available without JavaScript", async ({ browser }, info) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: info.project.use.viewport, locale: "ru-RU", colorScheme: "dark" });
  try {
    const page = await context.newPage();
    await page.goto((process.env.UI_PREVIEW_URL || "http://127.0.0.1:18080") + "/preview/admin-lora-training");
    await expect(page.getByLabel("Поиск", { exact: true })).toBeVisible();
    await page.getByLabel("Состояние", { exact: true }).selectOption("completed");
    await page.getByRole("button", { name: "Найти", exact: true }).click();
    await expect(page.locator("[data-training-id]")).toHaveCount(2);
    await expect(row(page, "03").getByRole("link", { name: "Скачать", exact: true })).toBeVisible();
    await expect(row(page, "03").getByRole("button", { name: "Удалить", exact: true })).toBeVisible();
    await assertNoViewportOverflow(page, "training native");
  } finally { await context.close(); }
});
