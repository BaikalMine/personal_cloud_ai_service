const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { settlePage, assertNoViewportOverflow } = require("./helpers.cjs");

let errors;
test.beforeEach(async ({ page }) => {
  errors = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto("/preview/components");
  await settlePage(page);
  await page.evaluate(() => {
    window.confirmationSubmits = [];
    for (const name of ["first", "second"]) {
      const form = document.createElement("form");
      form.id = "confirm-" + name;
      const label = document.createElement("label");
      label.textContent = name + " value";
      const input = document.createElement("input");
      input.name = "value";
      input.required = true;
      input.value = "ready";
      label.append(input);
      const button = document.createElement("button");
      button.type = "submit";
      button.name = "action";
      button.value = name;
      button.textContent = name + " action";
      button.dataset.confirm = "Confirm " + name + " action?";
      form.append(label, button);
      document.querySelector("main").prepend(form);
    }
    document.addEventListener("submit", event => {
      if (!event.target.id.startsWith("confirm-")) return;
      if (!event.defaultPrevented) window.confirmationSubmits.push(event.submitter.value);
      event.preventDefault();
    });
  });
});
test.afterEach(() => expect(errors).toEqual([]));

test("confirmation approval expires when native validation blocks resubmission", async ({ page }) => {
  await page.locator("#confirm-first button").click();
  await page.locator("#confirm-first input").evaluate(input => { input.value = ""; });
  await page.locator(".confirm-dialog .danger").click();
  await expect(page.locator(".confirm-dialog")).not.toBeVisible();
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual([]);
  await page.locator("#confirm-first input").fill("corrected");
  await page.locator("#confirm-first button").click();
  await expect(page.locator(".confirm-dialog")).toBeVisible();
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual([]);
  await page.locator(".confirm-dialog .danger").click();
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual(["first"]);
});

test("synchronous cancellation cannot execute a queued accept click", async ({ page }) => {
  await page.locator("#confirm-first button").click();
  await page.evaluate(() => {
    document.querySelector(".confirm-dialog .ghost").click();
    document.querySelector(".confirm-dialog .danger").click();
  });
  await expect(page.locator(".confirm-dialog")).not.toBeVisible();
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual([]);
  await expect(page.locator("#confirm-first button")).toBeFocused();
});

test("old close event cannot clear the replacement confirmation", async ({ page }) => {
  await page.locator("#confirm-first button").click();
  await page.evaluate(() => new Promise(resolve => {
    const dialog = document.querySelector(".confirm-dialog");
    dialog.addEventListener("close", resolve, { once: true });
    dialog.querySelector(".ghost").click();
    document.querySelector("#confirm-second button").click();
  }));
  await expect(page.locator(".confirm-dialog")).toContainText("Confirm second action?");
  await expect(page.locator(".confirm-dialog .ghost")).toBeFocused();
  await page.locator(".confirm-dialog .danger").click();
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual(["second"]);
});

test("removed or reassigned submitter cannot execute an obsolete confirmation", async ({ page }) => {
  for (const action of ["remove", "reassign", "disable"]) {
    await page.locator("#confirm-first button").click();
    await page.evaluate(action => {
      const button = document.querySelector("#confirm-first button");
      window.originalConfirmButton = button;
      if (action === "remove") button.remove();
      if (action === "reassign") button.setAttribute("form", "confirm-second");
      if (action === "disable") button.disabled = true;
    }, action);
    await page.locator(".confirm-dialog .danger").click();
    await expect(page.locator(".confirm-dialog")).not.toBeVisible();
    expect(await page.evaluate(() => window.confirmationSubmits)).toEqual([]);
    await page.evaluate(() => {
      const button = window.originalConfirmButton;
      button.removeAttribute("form");
      button.disabled = false;
      document.querySelector("#confirm-first").append(button);
    });
  }
});

test("pending confirmation keeps its original action and keyboard cancellation", async ({ page }) => {
  await page.locator("#confirm-first button").click();
  await page.locator("#confirm-second button").evaluate(button => button.click());
  await expect(page.locator(".confirm-dialog")).toContainText("Confirm first action?");
  await expect(page.locator(".confirm-dialog .ghost")).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(page.locator(".confirm-dialog .danger")).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(page.locator(".confirm-dialog .ghost")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.locator("#confirm-first button")).toBeFocused();
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual([]);
});

test("Escape closes only confirmation above another dialog", async ({ page }) => {
  await page.evaluate(() => {
    const outer = document.createElement("dialog");
    outer.id = "outer-confirm-context";
    outer.append(document.querySelector("#confirm-first"));
    document.body.append(outer);
    const trap = window.AIGatewayDialogFocus.createFocusTrap({ root: outer });
    outer.addEventListener("close", () => trap.deactivate());
    outer.showModal();
    trap.activate({ initialFocus: outer.querySelector("button"), onEscape: () => outer.close() });
  });
  await page.locator("#confirm-first button").click();
  await page.keyboard.press("Escape");
  await expect(page.locator(".confirm-dialog")).not.toBeVisible();
  await expect(page.locator("#outer-confirm-context")).toBeVisible();
  await expect(page.locator("#confirm-first button")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.locator("#outer-confirm-context")).not.toBeVisible();
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual([]);
});

test("native confirm fallback keeps each submission explicit", async ({ page }) => {
  await page.locator(".confirm-dialog").evaluate(dialog => { dialog.showModal = undefined; });
  const accepted = page.waitForEvent("dialog").then(dialog => dialog.accept());
  await page.locator("#confirm-first button").click();
  await accepted;
  await expect.poll(() => page.evaluate(() => window.confirmationSubmits)).toEqual(["first"]);
  const dismissed = page.waitForEvent("dialog").then(dialog => dialog.dismiss());
  await page.locator("#confirm-first button").click();
  await dismissed;
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual(["first"]);
});

for (const theme of ["light", "dark"]) test("long confirmation keeps actions visible in " + theme, async ({ page }, info) => {
  await page.emulateMedia({ colorScheme: theme });
  await page.locator("#confirm-first button").evaluate(button => {
    button.dataset.confirm = ("A selected resource with a long explanation.\n".repeat(80)) + "resource-" + "x".repeat(160);
  });
  await page.locator("#confirm-first button").click();
  const dialog = page.locator(".confirm-dialog");
  await expect(dialog).toHaveAccessibleDescription(/A selected resource/);
  await expect(dialog.locator(".ghost")).toBeFocused();
  const layout = await dialog.evaluate(node => {
    const body = node.querySelector(".confirm-dialog__body");
    const actions = node.querySelector(".confirm-dialog__actions").getBoundingClientRect();
    return { bodyScrollable: body.scrollHeight > body.clientHeight, actionsVisible: actions.top >= 0 && actions.bottom <= innerHeight, noHorizontalOverflow: node.scrollWidth <= node.clientWidth + 1 };
  });
  expect(layout).toEqual({ bodyScrollable: true, actionsVisible: true, noHorizontalOverflow: true });
  const audit = await new AxeBuilder({ page }).include(".confirm-dialog").analyze();
  expect(audit.violations).toEqual([]);
  await page.keyboard.press("Shift+Tab");
  await expect(dialog.locator(".confirm-dialog__body")).toBeFocused();
  await page.keyboard.press("End");
  await expect.poll(() => dialog.locator(".confirm-dialog__body").evaluate(node => Math.abs(node.scrollHeight - node.clientHeight - node.scrollTop))).toBeLessThanOrEqual(2);
  await assertNoViewportOverflow(page, "long confirmation " + theme);
  await page.screenshot({ path: info.outputPath("confirmation-" + theme + ".jpg"), type: "jpeg", quality: 70 });
  await page.keyboard.press("Escape");
  expect(await page.evaluate(() => window.confirmationSubmits)).toEqual([]);
});
