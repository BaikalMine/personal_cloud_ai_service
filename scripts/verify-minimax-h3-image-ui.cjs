const assert = require("node:assert/strict");
const path = require("node:path");
let playwright;
try { playwright = require("playwright"); }
catch { playwright = require("../node_modules/.pnpm/playwright@1.62.1/node_modules/playwright"); }

(async () => {
  const base = "http://127.0.0.1:8090";
  const browser = await playwright.chromium.launch({channel: "chrome"});
  try {
    for (const width of [390, 1440]) {
      const context = await browser.newContext({viewport: {width, height: 844}, isMobile: width === 390, hasTouch: width === 390});
      try {
        await context.addCookies([{name: "gateway_session", value: process.env.MINIMAX_IMAGE_TEST_SESSION, url: base}]);
        const page = await context.newPage();
        await page.goto(base + "/generate", {waitUntil: "load"});
        const edit = process.argv[3] === "minimax-h3-image-edit";
        const imageTab = page.locator(`.scenario-choice[data-workflow-id="${edit ? "image-to-image" : "text-to-image"}"]`);
        await imageTab.click();
        const dialog = page.locator("#studio-workflow-dialog");
        if (!await dialog.isVisible()) await page.locator("#studio-workflow-open").click();
        await dialog.locator(`[data-preset-id="${edit ? "minimax-h3-image-edit" : "minimax-h3-image"}"]`).click();
        const aspect = page.locator("#generation-aspect");
        const mp = page.locator("#generation-output-megapixels");
        const w = page.locator("#generation-width");
        const h = page.locator("#generation-height");
        if (edit) {
          const source = page.locator("#source-image");
          const reference = page.locator("#source-image-2");
          assert.equal(await source.isEnabled(), true);
          assert.equal(await reference.isEnabled(), true);
          await source.setInputFiles(path.join(process.argv[2], "landscape-4k.png"));
          await reference.setInputFiles(path.join(process.argv[2], "portrait-fashion.png"));
          await page.waitForFunction(() => document.querySelector("#generation-width").value === "3840");
          assert.equal(await h.inputValue(), "2176");
          assert.equal(await mp.inputValue(), "7.97");
          assert.equal(await aspect.inputValue(), "custom");
          assert.equal(await page.locator('[name="negative_prompt"]').isVisible(), false);
          await page.screenshot({path: path.join(process.argv[2], "edit-form-" + width + ".png"), fullPage: true});
          console.log("Edit browser smoke passed:", width);
          continue;
        }
        assert.equal(await aspect.inputValue(), "3:4");
        assert.equal(await mp.inputValue(), "4");
        assert.equal(await w.inputValue(), "1760");
        assert.equal(await h.inputValue(), "2336");
        assert.equal(await page.locator("#generation-steps").inputValue(), "6");
        assert.equal(await page.locator('[name="negative_prompt"]').isVisible(), false);
        await aspect.selectOption("16:9");
        assert.ok(Number(await w.inputValue()) > Number(await h.inputValue()));
        await w.fill("3840");
        await w.blur();
        await h.fill("2176");
        await h.blur();
        assert.equal(await aspect.inputValue(), "custom");
        assert.equal(await mp.inputValue(), "7.97");
        assert.equal(await w.inputValue(), "3840");
        assert.equal(await h.inputValue(), "2176");
        assert.equal(await mp.evaluate(input => input.checkValidity()), true);
        await page.locator('[name="positive_prompt"]').fill("Photo of an alpine lake.");
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
        await page.screenshot({path: path.join(process.argv[2], "form-" + width + ".png"), fullPage: true});
        console.log("Browser smoke passed:", width);
      } finally { await context.close(); }
    }
  } finally { await browser.close(); }
})().catch(error => { console.error(error.message); process.exitCode = 1; });
