// Run against a candidate-image hold container, never a live Harness service:
// HARNESS_CONTAINER=<network-none, no-user-volumes container> node --test integrations/harness/word-diff-ui.test.cjs
const { test, before, after } = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { mkdirSync } = require('node:fs');
const { join } = require('node:path');
const { chromium } = require('@playwright/test');

const colorScheme = process.env.TEST_COLOR_SCHEME || 'light';
assert.ok(['light', 'dark'].includes(colorScheme), 'TEST_COLOR_SCHEME must be light or dark');
const assets = '/opt/harness/node_modules/@deepseek-ai/dsh-web-frontend/dist/assets';
const path = '/synthetic/example.md';
const context = '# Unchanged **Markdown**  context';
const prefix = 'An unchanged sentence with  double spaces and\ttabs. '.repeat(12);
const oldLines = [context, `${prefix}Choose amber today.`, '- **Keep**  calm,\tfriend.  ', ''];
const newLines = [context, `${prefix}Choose violet today.`, '- **Keep**  calm;\tfriend.  ', ''];
const changedRows = [oldLines[1], oldLines[2], newLines[1], newLines[2]];
let browser, files;

before(async () => {
  const container = process.env.HARNESS_CONTAINER;
  assert.ok(container, 'HARNESS_CONTAINER must explicitly name the isolated candidate-image hold container');
  const read = file => execFileSync('docker', ['exec', container, 'cat', file], { maxBuffer: 32 * 1024 * 1024 });
  const names = execFileSync('docker', ['exec', container, 'ls', assets], { encoding: 'utf8' }).split(/\r?\n/);
  const find = pattern => {
    const matches = names.filter(name => pattern.test(name));
    assert.equal(matches.length, 1, `Expected one installed asset matching ${pattern}`);
    return matches[0];
  };
  const index = find(/^index-.*\.js$/), vendor = find(/^vendor-.*\.js$/);
  const indexCss = find(/^index-.*\.css$/), vendorCss = find(/^vendor-.*\.css$/);
  let frontend = read(`${assets}/${index}`).toString('utf8');
  const boot = [...frontend.matchAll(/const [\w$]+=globalThis\.dshDesktopBoot/g)];
  const maps = [...frontend.matchAll(/function ([\w$]+)\(\)\{return\{react:[^}]+"@deepseek-ai\/dsh-client-ui-primitives":[^}]+\}\}/g)];
  assert.equal(boot.length, 1, 'Unsupported frontend bootstrap');
  assert.equal(maps.length, 1, 'Unsupported frontend builtin map (OZ in the original fixture)');
  frontend = frontend.slice(0, boot[0].index) + `\nwindow.__fixtureModules = ${maps[0][1]}();\n`;
  let review = read('/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-deliverables/lib/client.js').toString('utf8');
  const marker = '\t\treturn module.exports;';
  assert.equal(review.split(marker).length, 2, 'Unsupported ReviewTab export boundary');
  review = review.replace(marker, '\t\twindow.__reviewFixture = { ReviewTab, createReviewStore };\n' + marker);
  let theme = read('/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-theme/lib/client.js').toString('utf8');
  assert.equal(theme.split(marker).length, 2, 'Unsupported theme export boundary');
  theme = theme.replace(marker, '\t\twindow.__themeFixture = { installThemeStyles, installIconSprite };\n' + marker);
  files = { index, vendor, indexCss, vendorCss, frontend, review, theme, read, extraAssets: new Map(),
    vendorJS: read(`${assets}/${vendor}`), indexCSS: read(`${assets}/${indexCss}`), vendorCSS: read(`${assets}/${vendorCss}`) };
  browser = await chromium.launch({ headless: true, ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH
    ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH } : {}) });
});
after(async () => browser?.close());

async function openFixture(kind, width) {
  const page = await browser.newPage({ viewport: { width, height: 900 } });
  await page.emulateMedia({ colorScheme });
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(() => {
    window.__copiedText = [];
    Object.defineProperty(navigator, 'clipboard', { configurable: true,
      value: { writeText: async text => { window.__copiedText.push(text); } } });
  });
  await page.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.origin !== 'http://fixture.invalid') return route.abort();
    if (url.pathname === '/') return route.fulfill({ contentType: 'text/html', body:
      `<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/assets/${files.vendorCss}"><link rel="stylesheet" href="/assets/${files.indexCss}"></head><body><div id="root"></div><script type="module" src="/assets/${files.index}"></script></body></html>` });
    if (/^\/assets\/(?:langs|fonts)\/[\w.-]+\.(?:js|woff2?)$/.test(url.pathname)) {
      if (!files.extraAssets.has(url.pathname)) files.extraAssets.set(url.pathname, files.read(assets + url.pathname.slice('/assets'.length)));
      return route.fulfill({ body: files.extraAssets.get(url.pathname), contentType: url.pathname.endsWith('.js')
        ? 'text/javascript' : url.pathname.endsWith('.woff2') ? 'font/woff2' : 'font/woff' });
    }
    const name = url.pathname.split('/').pop();
    const body = name === files.index ? files.frontend : name === files.vendor ? files.vendorJS
      : name === files.indexCss ? files.indexCSS : name === files.vendorCss ? files.vendorCSS : null;
    return body === null ? route.abort() : route.fulfill({ body, contentType: name.endsWith('.css') ? 'text/css' : 'text/javascript' });
  });
  try {
    await page.goto('http://fixture.invalid/');
    await page.waitForFunction(() => window.__fixtureModules);
    await page.evaluate(({ kind, source, theme, colorScheme, path, oldLines, newLines }) => {
      const modules = window.__fixtureModules, React = modules.react;
      const { createRoot } = modules['react-dom/client'];
      document.body.toggleAttribute('data-ds-dark-theme', colorScheme === 'dark');
      window.__ModuleLoader__ = { load: ({ factory }) => factory(name => modules[name]) };
      (0, eval)(theme);
      const themeContext = { effect: setup => { setup(); }, on() {} };
      window.__themeFixture.installThemeStyles(themeContext);
      window.__themeFixture.installIconSprite(themeContext);
      const root = document.getElementById('root');
      root.style.cssText = 'width:100%;min-width:0;height:850px;display:flex;flex-direction:column';
      if (kind === 'native') {
        const nativeDiffBlock = modules['@deepseek-ai/dsh-client-ui-primitives'].DiffBlock;
        if (typeof nativeDiffBlock !== 'function') throw new Error('Missing builtin nativeDiffBlock');
        createRoot(root).render(React.createElement(nativeDiffBlock, {
          diffs: [{ path, oldText: oldLines.join('\n') + '\n', newText: newLines.join('\n') + '\n' }], maxLines: 100,
          labels: { codeLabel: 'Code', copy: 'Copy', copied: 'Copied', wrapLabel: 'Wrap lines', unwrapLabel: 'Unwrap lines',
            collapse: 'Collapse', collapseAria: 'Collapse changes', expand: count => `More ${count}`, expandAria: count => `Show ${count} more lines` },
        }));
        return;
      }
      // Keep the installed store's defaults/actions; only replace framework binding.
      window.__ModuleLoader__ = { load: ({ factory }) => factory(name => name === '@deepseek-ai/dsh-client-store'
        ? { ...modules[name], defineStore: definition => definition } : modules[name]) };
      (0, eval)(source);
      const definition = window.__reviewFixture.createReviewStore();
      const tab = { id: 'synthetic-tab', contentId: 'dsh-resource://changes-review/session/synthetic/1/1',
        navigation: { revision: 1 }, signal: new AbortController().signal, actions: { openResource() {} } };
      const summary = { files: [{ path, display: 'example.md', added: 2, deleted: 2 }] };
      const diff = { kind: 'text', path, before: true, after: true, coarse: false, hunks: [{ oldStart: 1, oldLines: 4,
        newStart: 1, newLines: 4, lines: [' ' + oldLines[0], ...oldLines.slice(1, 3).map(line => '-' + line),
          ...newLines.slice(1, 3).map(line => '+' + line), ' '] }] };
      const map = value => new Proxy({}, { get: () => value });
      function Fixture() {
        const [store, setStore] = React.useState(() => definition.init());
        const actions = React.useMemo(() => Object.fromEntries(Object.entries(definition.actions).map(([name, action]) =>
          [name, (...args) => setStore(previous => { const next = structuredClone(previous); action(next, ...args); return next; })])), []);
        return React.createElement(window.__reviewFixture.ReviewTab, {
          useTabInfo: () => ({ tab }), sessionId: 'synthetic', useSessions: fn => fn({ byId: { synthetic: { cwd: '/synthetic' } } }),
          useStore: fn => fn(store), actions, useChangesSummary: fn => fn(map(summary)), useChangesDiff: fn => fn(map(diff)),
          usePresentedOpen: fn => fn({}), usePresentedHost: fn => fn('error'), loadChangesSummary() {}, loadChangesDiff() {},
          reloadPresentedHost() {}, openChanged() {}, renderSlot: () => null, t: key => key,
        });
      }
      createRoot(root).render(React.createElement(Fixture));
    }, { kind, source: files.review, theme: files.theme, colorScheme, path, oldLines, newLines });
    await page.locator(kind === 'native' ? '[data-diff]' : '[data-review-view]').waitFor();
    return { page, errors };
  } catch (error) {
    await page.close();
    throw new Error(`${kind} fixture failed: ${errors.join('; ')}; ${error.message}`, { cause: error });
  }
}

async function assertSelection(locator, expected) {
  assert.equal(await locator.textContent(), expected);
  const selected = await locator.evaluate(element => {
    const range = document.createRange();
    range.selectNodeContents(element);
    const selection = window.getSelection();
    selection.removeAllRanges(); selection.addRange(range);
    const text = selection.toString(); selection.removeAllRanges();
    return text;
  });
  assert.equal(selected, expected, 'Selection changed spaces, tabs, Markdown or punctuation');
}

async function assertViewport(page, body) {
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'Document viewport overflow');
  assert.equal(await body.evaluate(element => element.scrollWidth <= element.clientWidth + 1), true, 'Wrapped diff body overflow');
}

async function assertHighlightColors(body) {
  const styles = await body.locator('[data-word-change]').evaluateAll(words => {
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 1;
    const ctx = canvas.getContext('2d', { willReadFrequently: true });
    const rgba = css => {
      ctx.clearRect(0, 0, 1, 1); ctx.fillStyle = css; ctx.fillRect(0, 0, 1, 1);
      const value = Array.from(ctx.getImageData(0, 0, 1, 1).data);
      return [...value.slice(0, 3), value[3] / 255];
    };
    const over = (front, back) => [...front.slice(0, 3).map((value, index) => value * front[3] + back[index] * (1 - front[3])), 1];
    const background = element => {
      const chain = [];
      for (let node = element; node; node = node.parentElement) chain.unshift(node);
      return chain.reduce((color, node) => over(rgba(getComputedStyle(node).backgroundColor), color), [255, 255, 255, 1]);
    };
    const luminance = color => color.slice(0, 3).map(value => {
      const channel = value / 255;
      return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
    }).reduce((sum, value, index) => sum + value * [0.2126, 0.7152, 0.0722][index], 0);
    return words.map(word => {
      const bg = background(word), rowBg = background(word.closest('[data-diff-line]') || word.parentElement);
      const walker = document.createTreeWalker(word, NodeFilter.SHOW_TEXT), contrasts = [];
      while (walker.nextNode()) if (walker.currentNode.textContent) {
        const foreground = over(rgba(getComputedStyle(walker.currentNode.parentElement).color), bg);
        const a = luminance(foreground), b = luminance(bg);
        contrasts.push((Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05));
      }
      return { text: word.textContent, kind: word.dataset.wordChange,
        alpha: rgba(getComputedStyle(word).backgroundColor)[3],
        emphasis: Math.max(...bg.slice(0, 3).map((value, index) => Math.abs(value - rowBg[index]))),
        contrast: Math.min(...contrasts), background: bg };
    });
  });
  assert.equal(styles.length, 4, 'Expected four visibly highlighted word/punctuation spans');
  for (const style of styles) {
    assert.ok(style.alpha > 0, `Transparent word highlight: ${JSON.stringify(style)}`);
    assert.ok(style.emphasis > 5, `Word highlight is indistinguishable from its row: ${JSON.stringify(style)}`);
    assert.ok(style.contrast >= 4.5, `Word text contrast below 4.5:1: ${JSON.stringify(style)}`);
  }
  assert.notDeepEqual(styles.find(style => style.kind === 'del').background,
    styles.find(style => style.kind === 'add').background, 'Added/deleted word highlights must be distinct');
}

async function assertWordSpans(body) {
  assert.deepEqual({ del: await body.locator('[data-word-change="del"]').allTextContents(),
    add: await body.locator('[data-word-change="add"]').allTextContents() },
  { del: ['amber', ','], add: ['violet', ';'] }, 'Expected exact changed words/punctuation');
}

async function screenshot(page, name) {
  if (!process.env.DIFF_SCREENSHOT_DIRECTORY) return;
  mkdirSync(process.env.DIFF_SCREENSHOT_DIRECTORY, { recursive: true });
  await page.screenshot({ path: join(process.env.DIFF_SCREENSHOT_DIRECTORY, `${name}-${colorScheme}.png`), fullPage: true });
}

for (const width of [1440, 390]) {
  test(`native word diff preserves exact spans, text, copy and wrapped layout at ${width}px (${colorScheme})`, async () => {
    const { page, errors } = await openFixture('native', width);
    try {
      const block = page.locator('[data-diff]'), rows = block.locator(':scope > div:nth-child(2) > div');
      const expected = [path, context, ...changedRows, ''];
      assert.deepEqual(await rows.allTextContents(), expected);
      await assertWordSpans(block);
      const wrap = block.getByRole('button', { name: 'Wrap lines', exact: true });
      if (await wrap.getAttribute('aria-pressed') !== 'true') await wrap.click();
      assert.equal(await block.getAttribute('data-code-wrap'), 'true');
      await assertSelection(rows.nth(2), oldLines[1]);
      await assertSelection(rows.nth(5), newLines[2]);
      await block.getByRole('button', { name: 'Copy', exact: true }).click();
      await page.waitForFunction(() => window.__copiedText.length === 1);
      assert.deepEqual(await page.evaluate(() => window.__copiedText), [
        [path, '  ' + context, '- ' + oldLines[1], '- ' + oldLines[2], '+ ' + newLines[1], '+ ' + newLines[2], '  '].join('\n'),
      ]);
      await assertViewport(page, block.locator(':scope > div:nth-child(2)'));
      await screenshot(page, `word-diff-native-${width}`);
      await assertHighlightColors(block);
      assert.deepEqual(errors, []);
    } finally { await page.close(); }
  });

  test(`review defaults to wrapped split view and preserves text across modes at ${width}px (${colorScheme})`, async () => {
    const { page, errors } = await openFixture('review', width);
    try {
      const wrap = page.locator('[data-review-tool="wrap"]'), split = page.locator('[data-review-tool="split"]');
      const body = page.locator('[data-review-view]');
      assert.equal(await wrap.getAttribute('aria-pressed'), 'true');
      assert.equal(await split.getAttribute('aria-pressed'), 'true');
      for (const splitMode of [true, false]) {
        if (!splitMode) await split.click();
        assert.equal(await body.getAttribute('data-review-view'), splitMode ? 'split' : 'unified');
        assert.equal(await body.getAttribute('data-review-wrap'), 'true');
        await screenshot(page, `word-diff-review-${splitMode ? 'split' : 'unified'}-${width}`);
        await assertWordSpans(body);
        const texts = page.locator(splitMode ? '[data-diff-line] > span > span:last-child' : '[data-diff-line] > span:last-child');
        assert.deepEqual(await texts.allTextContents(), splitMode
          ? [context, context, oldLines[1], newLines[1], oldLines[2], newLines[2], '', '']
          : [context, ...changedRows, '']);
        await assertSelection(texts.nth(splitMode ? 5 : 4), newLines[2]);
        await assertViewport(page, body);
        await assertHighlightColors(body);
      }
      await split.click();
      await wrap.click();
      assert.equal(await body.getAttribute('data-review-wrap'), null);
      assert.equal(await body.getAttribute('data-review-view'), 'split');
      await assertWordSpans(body);
      const left = body.locator('[data-diff-side="left"] [data-diff-line] > span:last-child');
      const right = body.locator('[data-diff-side="right"] [data-diff-line] > span:last-child');
      assert.deepEqual(await left.allTextContents(), oldLines);
      assert.deepEqual(await right.allTextContents(), newLines);
      await assertSelection(right.nth(2), newLines[2]);
      await screenshot(page, `word-diff-review-split-nowrap-${width}`);
      await assertHighlightColors(body);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      await wrap.click();
      assert.equal(await wrap.getAttribute('aria-pressed'), 'true');
      assert.equal(await split.getAttribute('aria-pressed'), 'true');
      await assertViewport(page, body);
      assert.deepEqual(errors, []);
    } finally { await page.close(); }
  });
}
