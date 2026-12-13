const { test, expect } = require("@playwright/test");
const { settlePage } = require("./helpers.cjs");

const original = "A ceramic vase on a table, soft daylight.";
const deferred = () => {
  let resolve;
  const promise = new Promise(done => { resolve = done; });
  return { promise, resolve };
};
async function review(page) {
  await page.goto("/preview/generate");
  await settlePage(page);
  await page.locator("#positive-prompt").fill(original);
  await page.locator("#prompt-assistant-open").click();
  await page.locator("#prompt-assistant-improve").click();
  await expect(page.locator("#prompt-assistant-apply")).toBeEnabled();
}
test.beforeEach(async ({ page }) => {
  page.on("dialog", dialog => dialog.type() === "beforeunload" ? dialog.accept() : dialog.dismiss());
});

test("late Apply acknowledgement cannot consume a newer editable proposal", async ({ page }) => {
  const arrived = deferred(), release = deferred();
  let calls = 0;
  await page.route("**/generate/prompt-assistant/decision", async route => {
    calls++;
    arrived.resolve(new URLSearchParams(route.request().postData()));
    await release.promise;
    await route.fulfill({ json: { decision: "applied" } });
  });
  await review(page);
  const proposed = await page.locator("#prompt-assistant-draft").inputValue();
  await page.locator("#prompt-assistant-apply").click();
  const body = await arrived.promise;
  expect(body.get("final_prompt")).toBe(proposed);
  await expect(page.locator("#prompt-assistant-apply")).toBeDisabled();
  await page.locator("#prompt-assistant-draft").fill("A newer manually edited proposal.");
  release.resolve();
  await expect(page.locator("#prompt-assistant-stale")).toBeVisible();
  await expect(page.locator("#prompt-assistant")).toBeVisible();
  await expect(page.locator("#positive-prompt")).toHaveValue(original);
  await expect(page.locator("#prompt-assistant-draft")).toHaveValue("A newer manually edited proposal.");
  expect(calls).toBe(1);
});

test("late Keep acknowledgement cannot approve a changed editor or move its focus", async ({ page }) => {
  const arrived = deferred(), release = deferred();
  await page.route("**/generate/prompt-assistant/decision", async route => {
    arrived.resolve(new URLSearchParams(route.request().postData()));
    await release.promise;
    await route.fulfill({ json: { decision: "kept_original" } });
  });
  await review(page);
  await page.locator("#prompt-assistant-keep").click();
  expect((await arrived.promise).get("decision")).toBe("kept_original");
  await page.keyboard.press("Escape");
  await page.locator("#positive-prompt").fill("A new scene written while saving the previous choice.");
  release.resolve();
  await expect(page.locator("#prompt-assistant-improve")).toBeEnabled();
  await expect(page.locator("#positive-prompt")).toBeFocused();
  await expect(page.locator("#prompt-assistant")).not.toBeVisible();
  await page.locator("#prompt-assistant-open").click();
  await expect(page.locator("#prompt-assistant-stale")).toBeVisible();
  await expect(page.locator("#prompt-assistant-apply")).toBeDisabled();
  await page.locator("#prompt-assistant-keep").click();
  await expect(page.locator("#prompt-assistant")).not.toBeVisible();
  await expect(page.locator("#positive-prompt")).toHaveValue("A new scene written while saving the previous choice.");
});

test("failed decision preserves both texts and retries only after an explicit click", async ({ page }, info) => {
  let calls = 0;
  await page.route("**/generate/prompt-assistant/decision", route => {
    calls++;
    return calls === 1
      ? route.fulfill({ status: 503, json: { error: "Choice could not be saved." } })
      : route.fulfill({ json: { decision: "edited_after_apply" } });
  });
  await review(page);
  await page.locator("#prompt-assistant-draft").fill("My revised vase with warm light.");
  await page.locator("#prompt-assistant-apply").click();
  await expect(page.locator("#prompt-assistant-state")).toContainText("Choice could not be saved.");
  await expect(page.locator("#positive-prompt")).toHaveValue(original);
  await expect(page.locator("#prompt-assistant-draft")).toHaveValue("My revised vase with warm light.");
  await expect(page.locator("#prompt-assistant-apply")).toBeEnabled();
  await page.screenshot({ path: info.outputPath("assistant-decision-error.png") });
  expect(calls).toBe(1);
  await page.locator("#prompt-assistant-apply").click();
  await expect(page.locator("#prompt-assistant")).not.toBeVisible();
  await expect(page.locator("#positive-prompt")).toHaveValue("My revised vase with warm light.");
  expect(calls).toBe(2);
});

test("a contradictory decision reply never applies a proposal", async ({ page }) => {
  await page.route("**/generate/prompt-assistant/decision", route => route.fulfill({ json: { decision: "kept_original" } }));
  await review(page);
  await page.locator("#prompt-assistant-apply").click();
  await expect(page.locator("#prompt-assistant-state")).toContainText("Не удалось подтвердить сохранённый выбор");
  await expect(page.locator("#positive-prompt")).toHaveValue(original);
  await expect(page.locator("#prompt-assistant")).toBeVisible();
});
