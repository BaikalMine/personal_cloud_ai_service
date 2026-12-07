// Run from gateway-src: node --test integrations/harness/write-diff-ui.test.cjs
// Reads only installed frontend assets from HARNESS_CONTAINER; no Harness service is contacted.
const { test, before, after } = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { chromium } = require('@playwright/test');

const container = process.env.HARNESS_CONTAINER || 'ai-gateway-harness';
const assets = '/opt/harness/node_modules/@deepseek-ai/dsh-web-frontend/dist/assets';
const toolFile = '/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-tool/lib/client.js';
const readInstalled = path => execFileSync('docker', ['exec', container, 'cat', path], { maxBuffer: 32 * 1024 * 1024 });
const replaceOnce = (source, before, after) => {
  assert.equal(source.split(before).length, 2, `Unsupported installed frontend: ${before}`);
  return source.replace(before, after);
};

let browser, files;
before(async () => {
  const names = execFileSync('docker', ['exec', container, 'ls', assets], { encoding: 'utf8' }).split(/\r?\n/);
  const find = pattern => {
    const matches = names.filter(name => pattern.test(name));
    assert.equal(matches.length, 1, `Expected one asset matching ${pattern}`);
    return matches[0];
  };
  const index = find(/^index-.*\.js$/), vendor = find(/^vendor-.*\.js$/);
  const indexCss = find(/^index-.*\.css$/), vendorCss = find(/^vendor-.*\.css$/);
  let frontend = readInstalled(`${assets}/${index}`).toString('utf8');
  const boots = [...frontend.matchAll(/const [\w$]+=globalThis\.dshDesktopBoot/g)];
  const maps = [...frontend.matchAll(/staticModules:([\w$]+)\(\)/g)];
  assert.equal(boots.length, 1, 'Unsupported frontend bootstrap');
  assert.equal(maps.length, 1, 'Unsupported static module map');
  frontend = frontend.slice(0, boots[0].index) + `\nwindow.__fixtureModules = ${maps[0][1]}();\n`;
  let tool = readInstalled(toolFile).toString('utf8');
  tool = replaceOnce(tool, '\t\treturn module.exports;',
    '\t\twindow.__fixtureTool = { ToolRow, diffCardModel };\n\t\treturn module.exports;');
  files = { index, vendor, indexCss, vendorCss, frontend, tool,
    vendorJS: readInstalled(`${assets}/${vendor}`),
    indexCSS: readInstalled(`${assets}/${indexCss}`), vendorCSS: readInstalled(`${assets}/${vendorCss}`) };
  browser = await chromium.launch({ headless: true, ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH
    ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH } : {}) });
});
after(async () => { await browser?.close(); });

async function openWriteCard(large = false) {
  const page = await browser.newPage({ viewport: { width: Number(process.env.TEST_VIEWPORT_WIDTH || 1440), height: 900 } });
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.origin !== 'http://fixture.invalid') return route.abort();
    const name = url.pathname.split('/').pop();
    if (url.pathname === '/') return route.fulfill({ contentType: 'text/html', body:
      `<html><head><link rel="stylesheet" href="/assets/${files.vendorCss}"><link rel="stylesheet" href="/assets/${files.indexCss}"></head><body><div id="root"></div><script type="module" src="/assets/${files.index}"></script></body></html>` });
    const body = name === files.index ? files.frontend : name === files.vendor ? files.vendorJS
      : name === files.indexCss ? files.indexCSS : name === files.vendorCss ? files.vendorCSS : null;
    return body === null ? route.abort() : route.fulfill({ body, contentType: name.endsWith('.css') ? 'text/css' : 'text/javascript' });
  });
  await page.goto('http://fixture.invalid/');
  await page.waitForFunction(() => window.__fixtureModules);
  await page.evaluate(({ source, large }) => {
    window.__ModuleLoader__ = { load: ({ factory }) => factory(name => window.__fixtureModules[name]) };
    (0, eval)(source);
    const React = window.__fixtureModules.react;
    const { createRoot } = window.__fixtureModules['react-dom/client'];
    const lines = (prefix, count, start) => Array.from({ length: count }, (_, i) => `${prefix}-${String(i + start).padStart(2, '0')}`);
    const oldLines = lines('removed', large ? 180 : 23, 1), newLines = lines('added', large ? 180 : 24, 1);
    const path = '/synthetic/example.txt';
    const diffs = [
      { path, oldText: oldLines.slice(0, 12).join('\n'), newText: newLines.slice(0, 12).join('\n') },
      { path, oldText: oldLines.slice(12).join('\n'), newText: newLines.slice(12).join('\n') }
    ];
    const block = { kind: 'tool-result', isError: false,
      call: { name: 'write', argsRaw: JSON.stringify({ file_path: path, content: newLines.join('\n') }) },
      meta: { path, operation: 'update', diffs } };
    const diff = window.__fixtureTool.diffCardModel(block);
    if (!diff || diff.card.diffs.length !== 2) throw new Error('Synthetic write was not mapped to both hunks');
    const t = (key, args) => ({ 'diff.expandRest': `... more ${args?.count} lines`,
      'diff.expandAria': `Show ${args?.count} more lines`, 'diff.collapseAria': 'Collapse changes',
      collapse: 'Collapse', copy: 'Copy', copied: 'Copied' }[key] || key);
    function disclosure() {
      const [expanded, setExpanded] = React.useState(false);
      return { expanded, toggle: () => setExpanded(value => !value) };
    }
    createRoot(document.getElementById('root')).render(React.createElement(window.__fixtureTool.ToolRow, {
      t, variant: 'write', toolName: 'write', title: 'Write', summary: path,
      state: 'done', diff, useDisclosure: disclosure
    }));
  }, { source: files.tool, large });
  await page.getByText('Write', { exact: true }).click();
  await page.locator('[data-diff]').waitFor();
  const summary = await page.locator('[data-tool="write"]').innerText();
  assert.match(summary, large ? /\+180/ : /\+24/);
  assert.match(summary, large ? /[−-]180/ : /[−-]23/);
  assert.deepEqual(errors, [], 'Unexpected frontend errors');
  return page;
}

async function assertAllChanges(page) {
  const rows = page.locator('[data-diff] > div:nth-child(2) > div');
  const text = await rows.allTextContents();
  for (const [prefix, count] of [['removed', 23], ['added', 24]]) {
    for (let i = 1; i <= count; i++) {
      const value = `${prefix}-${String(i).padStart(2, '0')}`;
      assert.equal(text.filter(row => row === value).length, 1, `Expected visible diff row ${value}`);
      assert.equal(await rows.filter({ hasText: value }).isVisible(), true, `${value} is not visible`);
    }
  }
}

test('write card shows all 47 changed lines immediately on expansion', async () => {
  const page = await openWriteCard();
  try {
    await assertAllChanges(page);
    assert.equal(await page.getByRole('button', { name: /Show \d+ more lines/ }).count(), 0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, 'horizontal viewport overflow');
    if (process.env.DIFF_SCREENSHOT_PATH) await page.screenshot({ path: process.env.DIFF_SCREENSHOT_PATH });
  } finally { await page.close(); }
});

test('existing show-more control reveals all 47 lines across both hunks', async () => {
  const page = await openWriteCard();
  try {
    const more = page.getByRole('button', { name: /Show \d+ more lines/ });
    if (await more.count()) await more.click();
    await assertAllChanges(page);
  } finally { await page.close(); }
});

test('very large changes retain an explicit show-more control', async () => {
  const page = await openWriteCard(true);
  try {
    const more = page.getByRole('button', { name: /Show \d+ more lines/ });
    assert.equal(await more.count(), 1);
    await more.click();
    await page.getByText('removed-100', { exact: true }).waitFor();
    await page.getByText('added-100', { exact: true }).waitFor();
  } finally { await page.close(); }
});
