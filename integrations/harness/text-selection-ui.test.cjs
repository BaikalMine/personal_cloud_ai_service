const { test, before, after } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const { chromium } = require('@playwright/test');
const root = __dirname;
let browser;
before(async () => { browser = await chromium.launch({ headless: true }); });
after(async () => { await browser?.close(); });
const guard = readFileSync(join(root, 'ui/client.template.js'), 'utf8').split('/* TEXT_SELECTION_START */')[1].split('/* TEXT_SELECTION_END */')[0];
const css = readFileSync(join(root, 'ui/mobile.css'), 'utf8');
async function fixture(width, install = true) {
  const page = await browser.newPage({ viewport: { width, height: 844 }, isMobile: width < 600, hasTouch: width < 600 });
  await page.setContent(`<body data-gateway-harness><header data-textpreview-path>selection-fixture.txt</header>
    <div class="gateway-file-toolbar"><button>Back to chat</button><button>Find and chapters</button><input aria-label="Search" value="editable field text"></div>
    <div data-textpreview-body><div data-code-preview><div data-code-block-content style="height:260px;overflow:auto"><pre tabindex="0">${Array.from({ length: 120 }, (_, i) => `Line ${i + 1}: entirely synthetic document text.`).join('\n')}</pre></div></div></div>
    <div data-document-markdown><h2>Markdown heading</h2><p>Separate synthetic Markdown document.</p></div>
    <nav data-conversation-tabs><button>Chat</button><button>Progress</button></nav>
    <div data-conversation-content><p>Synthetic chat message for selection testing.</p></div>
    <textarea aria-label="Message">editable message text</textarea></body>`);
  await page.addStyleTag({ content: css + '\nbody{margin:0;background:#141414;color:#eee;font:16px/1.5 system-ui}header,.gateway-file-toolbar,nav{padding:12px}pre{margin:0;padding:16px;white-space:pre-wrap;overflow-wrap:anywhere}button,input,textarea{font:inherit} [data-document-markdown],[data-conversation-content]{padding:12px}' });
  if (install) await page.addScriptTag({ content: `${guard}\nwindow.disposeSelection = installTextSelectionBoundary();` });
  return page;
}
async function select(page, selector, backward = false) {
  await page.locator(selector).evaluate((el, backward) => {
    el.tabIndex = -1; el.focus();
    const text = el.firstChild, selected = getSelection();
    selected.setBaseAndExtent(text, backward ? 20 : 2, text, backward ? 2 : 20);
  }, backward);
  await page.waitForTimeout(25);
}
for (const width of [390, 1440]) {
  test(`reproduces page-wide select-all before fix at ${width}`, async () => {
    const page = await fixture(width, false);
    try {
      await select(page, 'pre');
      await page.keyboard.press('Control+a');
      const selected = await page.evaluate(() => getSelection().toString());
      assert(selected.includes('Synthetic chat message'), 'unfixed select-all escapes document');
    } finally { await page.close(); }
  });
  test(`document select-all excludes chrome and other panes at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      await page.keyboard.press('Control+a');
      assert.equal(await page.evaluate(() => getSelection().toString()), await page.locator('pre').textContent());
      for (const selector of ['.gateway-file-toolbar', '[data-textpreview-path]', '[data-conversation-tabs]']) {
        assert.equal(await page.locator(selector).evaluate(el => getComputedStyle(el).userSelect), 'none');
      }
    } finally { await page.close(); }
  });
  test(`selectionchange never rewrites a transient native range at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      const before = await page.evaluate(() => {
        const range = document.createRange(); range.selectNodeContents(document.body);
        const selected = getSelection(); selected.removeAllRanges(); selected.addRange(range);
        window.__nativeSelection = { anchor: selected.anchorNode, focus: selected.focusNode, start: selected.anchorOffset, end: selected.focusOffset };
        return selected.toString();
      });
      await page.waitForTimeout(25);
      assert.equal(await page.evaluate(() => getSelection().toString()), before);
      assert(await page.evaluate(() => {
        const selected = getSelection(), original = window.__nativeSelection;
        return selected.anchorNode === original.anchor && selected.focusNode === original.focus && selected.anchorOffset === original.start && selected.focusOffset === original.end;
      }));
    } finally { await page.close(); }
  });
  test(`backward handle extension retains native endpoints at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre', true);
      await page.evaluate(() => getSelection().setBaseAndExtent(document.querySelector('pre').firstChild, 20, document.body, 0));
      await page.waitForTimeout(25);
      const result = await page.evaluate(() => ({ anchor: getSelection().anchorOffset, focusIsBody: getSelection().focusNode === document.body, focusOffset: getSelection().focusOffset }));
      assert.equal(result.anchor, 20);
      assert(result.focusIsBody);
      assert.equal(result.focusOffset, 0);
    } finally { await page.close(); }
  });
  test(`scrolling preserves exact native endpoints at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      const result = await page.evaluate(async () => {
        const selected = getSelection(), anchor = selected.anchorNode, focus = selected.focusNode;
        const text = selected.toString(), start = selected.anchorOffset, end = selected.focusOffset;
        const scroll = document.querySelector('[data-code-block-content]');
        for (const top of [1500, 2600, 0]) { scroll.scrollTop = top; await new Promise(resolve => setTimeout(resolve, 30)); }
        return text === selected.toString() && anchor === selected.anchorNode && focus === selected.focusNode && start === selected.anchorOffset && end === selected.focusOffset;
      });
      assert(result);
    } finally { await page.close(); }
  });
  test(`copyable fragment keeps its middle-of-chapter start during extension at ${width}`, async () => {
    const page = await fixture(width);
    try {
      const expected = await page.locator('pre').evaluate(el => {
        el.focus();
        const node = el.firstChild, start = node.textContent.indexOf('Line 45:') + 9;
        getSelection().setBaseAndExtent(node, start, node, start + 10);
        return start;
      });
      await page.waitForTimeout(25);
      const result = await page.evaluate(async () => {
        const selected = getSelection(), node = selected.anchorNode, start = selected.anchorOffset;
        const scroll = document.querySelector('[data-code-block-content]');
        let rewrites = 0;
        const nativeSet = selected.setBaseAndExtent.bind(selected);
        selected.setBaseAndExtent = (...args) => { rewrites++; return nativeSet(...args); };
        for (let i = 0; i < 15; i++) {
          selected.modify('extend', 'forward', 'word');
          scroll.scrollTop += 70;
          await new Promise(resolve => setTimeout(resolve, 10));
        }
        return { anchorUnchanged: selected.anchorNode === node && selected.anchorOffset === start,
          start: selected.anchorOffset, text: selected.toString(), expected: node.textContent.slice(start, selected.focusOffset), rewrites };
      });
      assert(result.anchorUnchanged);
      assert.equal(result.start, expected);
      assert.equal(result.text, result.expected);
      assert(!result.text.includes('Line 1:'));
      assert.equal(result.rewrites, 0);
    } finally { await page.close(); }
  });
  test(`transient outside start is not reset to chapter start by the application at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      const before = await page.evaluate(() => {
        const selected = getSelection(), node = document.querySelector('pre').firstChild;
        selected.setBaseAndExtent(document.body, 0, node, node.textContent.indexOf('Line 50:') + 12);
        let calls = 0;
        const nativeSet = selected.setBaseAndExtent.bind(selected);
        selected.setBaseAndExtent = (...args) => { calls++; return nativeSet(...args); };
        window.__selectionCalls = () => calls;
        window.__selectionBefore = { anchor: selected.anchorNode, offset: selected.anchorOffset, focus: selected.focusNode, end: selected.focusOffset };
        return selected.toString();
      });
      await page.waitForTimeout(50);
      assert.equal(await page.evaluate(() => getSelection().toString()), before);
      assert(await page.evaluate(() => {
        const selected = getSelection(), before = window.__selectionBefore;
        return selected.anchorNode === before.anchor && selected.anchorOffset === before.offset && selected.focusNode === before.focus && selected.focusOffset === before.end;
      }));
      assert.equal(await page.evaluate(() => window.__selectionCalls()), 0);
    } finally { await page.close(); }
  });
  test(`Markdown and chat select-all use their own scopes at ${width}`, async () => {
    const page = await fixture(width);
    try {
      for (const selector of ['[data-document-markdown] p', '[data-conversation-content] p']) {
        await select(page, selector);
        await page.keyboard.press('Control+a');
        const scope = selector.split(' ')[0];
        const selected = await page.evaluate(() => getSelection().toString());
        assert(selected.includes((await page.locator(selector).textContent()).trim()));
        assert(!selected.includes('Line 1:'));
        assert(await page.locator(scope).evaluate(el => el.contains(getSelection().anchorNode) && el.contains(getSelection().focusNode)));
      }
    } finally { await page.close(); }
  });
  test(`editable controls retain native select-all at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      for (const selector of ['input', 'textarea']) {
        const input = page.locator(selector);
        await input.focus(); await page.keyboard.press('Control+a');
        assert(await input.evaluate(el => el.selectionStart === 0 && el.selectionEnd === el.value.length));
      }
    } finally { await page.close(); }
  });
  test(`selection guard disposes without leaving document handlers at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      await page.evaluate(() => window.disposeSelection());
      await page.keyboard.press('Control+a');
      assert((await page.evaluate(() => getSelection().toString())).includes('Synthetic chat message'));
    } finally { await page.close(); }
  });
  test(`focused reader wins over stale selection at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      await page.locator('[data-document-markdown]').evaluate(el => { el.tabIndex = 0; el.focus(); });
      await page.keyboard.press('Control+a');
      assert((await page.evaluate(() => getSelection().toString())).includes('Separate synthetic Markdown'));
      assert(!(await page.evaluate(() => getSelection().toString())).includes('Line 1:'));
    } finally { await page.close(); }
  });
  test(`toolbar focus does not hijack select-all into an old reader at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      await page.getByRole('button', { name: 'Find and chapters' }).focus();
      const prevented = await page.evaluate(() => {
        const event = new KeyboardEvent('keydown', { key: 'a', ctrlKey: true, bubbles: true, cancelable: true });
        document.activeElement.dispatchEvent(event);
        return event.defaultPrevented;
      });
      assert.equal(prevented, false);
    } finally { await page.close(); }
  });
  test(`copy shortcut retains the chosen native fragment at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      const before = await page.evaluate(() => getSelection().toString());
      await page.evaluate(() => {
        document.addEventListener('copy', event => {
          window.__copyFragment = getSelection().toString();
          event.preventDefault(); // Do not replace the user's system clipboard during this synthetic test.
        }, { once: true });
      });
      await page.keyboard.press('Control+c');
      assert.equal(await page.evaluate(() => window.__copyFragment), before);
      assert.equal(await page.evaluate(() => getSelection().toString()), before);
    } finally { await page.close(); }
  });
  test(`modal reader cannot select background document at ${width}`, async () => {
    const page = await fixture(width);
    try {
      await select(page, 'pre');
      await page.evaluate(() => {
        const dialog = document.createElement('dialog');
        dialog.innerHTML = '<div data-gateway-navigator-text tabindex="0">Synthetic modal document text.</div>';
        document.body.append(dialog); dialog.showModal();
        dialog.firstChild.focus();
      });
      await page.keyboard.press('Control+a');
      assert.equal(await page.evaluate(() => getSelection().toString()), 'Synthetic modal document text.');
    } finally { await page.close(); }
  });
  test(`nested contenteditables retain native select-all at ${width}`, async () => {
    const page = await fixture(width);
    try {
      for (const mode of ['true', 'plaintext-only']) {
        await page.locator('[data-conversation-content]').evaluate((el, mode) => { el.innerHTML = `<div contenteditable="${mode}">Editable nested text.</div>`; }, mode);
        await page.locator('[contenteditable]').focus();
        await page.keyboard.press('Control+a');
        assert.equal(await page.evaluate(() => getSelection().toString()), 'Editable nested text.');
      }
    } finally { await page.close(); }
  });
}
