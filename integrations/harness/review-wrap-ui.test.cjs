const { test, before, after } = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { chromium } = require('@playwright/test');
const { pathToFileURL } = require('node:url');
const { join } = require('node:path');

const container = process.env.HARNESS_CONTAINER || 'ai-gateway-harness';
const assets = '/opt/harness/node_modules/@deepseek-ai/dsh-web-frontend/dist/assets';
const read = path => execFileSync('docker', ['exec', container, 'cat', path], { maxBuffer: 32 * 1024 * 1024 });
let browser, files;

before(async () => {
  const names = execFileSync('docker', ['exec', container, 'ls', assets], { encoding: 'utf8' }).split(/\r?\n/);
  const find = regex => { const found = names.filter(name => regex.test(name)); assert.equal(found.length, 1); return found[0]; };
  const index = find(/^index-.*\.js$/), vendor = find(/^vendor-.*\.js$/);
  const indexCss = find(/^index-.*\.css$/), vendorCss = find(/^vendor-.*\.css$/);
  let frontend = read(`${assets}/${index}`).toString('utf8');
  const boots = [...frontend.matchAll(/const [\w$]+=globalThis\.dshDesktopBoot/g)];
  const maps = [...frontend.matchAll(/staticModules:([\w$]+)\(\)/g)];
  assert.equal(boots.length, 1);
  assert.equal(maps.length, 1);
  frontend = frontend.slice(0, boots[0].index) + `\nwindow.__fixtureModules = ${maps[0][1]}();\n`;
  const { enableDocumentWrap } = await import(pathToFileURL(join(__dirname, 'tools/patch-document-wrap.mjs')));
  let client = read('/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-deliverables/lib/client.js').toString('utf8');
  assert.equal(enableDocumentWrap(client), client, 'installed review default is not patched');
  const marker = '\t\treturn module.exports;';
  assert.equal(client.split(marker).length, 2);
  client = client.replace(marker, '\t\twindow.__reviewFixture = { ReviewTab };\n' + marker);
  files = { index, vendor, indexCss, vendorCss, frontend, client, vendorJS: read(`${assets}/${vendor}`),
    indexCSS: read(`${assets}/${indexCss}`), vendorCSS: read(`${assets}/${vendorCss}`) };
  browser = await chromium.launch({ headless: true });
});
after(async () => browser?.close());

for (const width of [390, 1440]) test(`review wrap defaults on and can be toggled at ${width}px`, async () => {
  const page = await browser.newPage({ viewport: { width, height: 850 } });
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  await page.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.origin !== 'http://fixture.invalid') return route.abort();
    const name = url.pathname.split('/').pop();
    if (url.pathname === '/') return route.fulfill({ contentType: 'text/html', body: `<html><head><link rel="stylesheet" href="/assets/${files.vendorCss}"><link rel="stylesheet" href="/assets/${files.indexCss}"></head><body><div id="root"></div><script type="module" src="/assets/${files.index}"></script></body></html>` });
    const body = name === files.index ? files.frontend : name === files.vendor ? files.vendorJS : name === files.indexCss ? files.indexCSS : name === files.vendorCss ? files.vendorCSS : null;
    return body === null ? route.abort() : route.fulfill({ body, contentType: name.endsWith('.css') ? 'text/css' : 'text/javascript' });
  });
  try {
    await page.goto('http://fixture.invalid/');
    await page.waitForFunction(() => window.__fixtureModules);
    await page.evaluate(source => {
      window.__ModuleLoader__ = { load: ({ factory }) => factory(name => window.__fixtureModules[name]) };
      (0, eval)(source);
      const React = window.__fixtureModules.react, { createRoot } = window.__fixtureModules['react-dom/client'];
      const tab = { id: 'tab', contentId: 'dsh-resource://changes-review/session/synthetic/1/1', navigation: { revision: 1 }, signal: new AbortController().signal, actions: { openResource() {} } };
      const lines = ['-' + 'old line '.repeat(90), '+' + 'new line '.repeat(90)];
      const summary = { files: [{ path: '/synthetic/example.txt', display: 'example.txt', added: 1, deleted: 1 }] };
      const diff = { kind: 'text', path: '/synthetic/example.txt', hunks: [{ oldStart: 1, oldLines: 1, newStart: 1, newLines: 1, lines }] };
      const map = value => new Proxy({}, { get: () => value });
      function Fixture() {
        const [byTab, setByTab] = React.useState({});
        const actions = React.useMemo(() => ({
          navigated: (id, revision, index) => setByTab(old => ({ ...old, [id]: old[id] ? { ...old[id], index, navigated: revision } : { index, split: true, wrap: true, navigated: revision } })),
          toggledWrap: id => setByTab(old => ({ ...old, [id]: { ...old[id], wrap: !old[id].wrap } })),
          toggledSplit: id => setByTab(old => ({ ...old, [id]: { ...old[id], split: !old[id].split } })), forget() {}, selected() {},
        }), []);
        return React.createElement(window.__reviewFixture.ReviewTab, {
          useTabInfo: () => ({ tab }), sessionId: 'synthetic', useSessions: fn => fn({ byId: { synthetic: { cwd: '/synthetic' } } }),
          useStore: fn => fn({ byTab }), actions, useChangesSummary: fn => fn(map(summary)), useChangesDiff: fn => fn(map(diff)),
          usePresentedOpen: fn => fn({}), usePresentedHost: fn => fn('error'), loadChangesSummary() {}, loadChangesDiff() {}, reloadPresentedHost() {}, openChanged() {}, renderSlot: () => null, t: key => key,
        });
      }
      createRoot(document.getElementById('root')).render(React.createElement(Fixture));
    }, files.client);
    const wrap = page.locator('[data-review-tool="wrap"]');
    try { await wrap.waitFor({ timeout: 5000 }); } catch (error) { throw new Error(`Review did not render: ${errors.join('; ')}; ${error.message}`); }
    assert.equal(await wrap.getAttribute('aria-pressed'), 'true');
    assert.equal(await page.locator('[data-review-wrap]').count(), 1);
    await wrap.click();
    assert.equal(await wrap.getAttribute('aria-pressed'), 'false');
    await wrap.click();
    assert.equal(await wrap.getAttribute('aria-pressed'), 'true');
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    assert.deepEqual(errors, []);
  } finally { await page.close(); }
});
