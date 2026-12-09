const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { once } = require('node:events');
const { createServer } = require('node:net');
const { chromium, expect } = require(process.env.HARNESS_PLAYWRIGHT_TEST || '@playwright/test');

const [, , role, container] = process.argv;
assert.match(container, /^harness-reasoning-qa-(admin|users)-[0-9a-f]{8}$/);
const base = 'http://127.0.0.1:38196/harness/';
const modelNames = ['Gemma 31B', 'Gemma E4B', 'Qwen 27B', 'Qwen4 128K', 'Qwen4 256K'];
const effortMenu = /^(Effort|\u0420\u0430\u0441\u0441\u0443\u0436\u0434\u0435\u043d\u0438\u044f|\u0423\u0441\u0438\u043b\u0438\u0435)/i;
const defaultLabel = /^(Default|\u041f\u043e \u0443\u043c\u043e\u043b\u0447\u0430\u043d\u0438\u044e)$/i;

// Keep Docker networking disabled; bridge only this synthetic HTTP/WebSocket endpoint.
const peers = new Set();
const bridge = createServer(socket => {
  const peer = spawn('docker', ['exec', '-i', container, 'node', '-e',
    'const s=require("node:net").connect(8096,"127.0.0.1");s.on("error",()=>process.exit(1));process.stdin.pipe(s);s.pipe(process.stdout);s.on("close",()=>process.exit());'],
  { stdio: ['pipe', 'pipe', 'ignore'], windowsHide: true });
  peers.add(peer);
  peer.on('error', () => socket.destroy());
  peer.stdin.on('error', () => socket.destroy());
  peer.on('close', () => { peers.delete(peer); socket.destroy(); });
  socket.on('error', () => peer.kill());
  socket.on('close', () => peer.kill());
  socket.pipe(peer.stdin);
  peer.stdout.pipe(socket);
});

(async () => {
  bridge.listen(38196, '127.0.0.1');
  await once(bridge, 'listening');
  let browser;
  try {
    browser = await chromium.launch({ executablePath: process.env.HARNESS_CHROMIUM_BINARY,
      args: ['--disable-background-networking', '--no-proxy-server', '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'] });
    for (const width of [1440, 390]) {
      const page = await browser.newPage({ viewport: { width, height: 900 }, locale: 'en-US', serviceWorkers: 'block' });
      page.setDefaultTimeout(8000);
      await page.route('**/*', route => route.request().url().startsWith(base) ? route.continue() : route.abort());
      await page.goto(base, { timeout: 45000 });
      const picker = page.locator('button[aria-haspopup="menu"]').filter({ hasText: /Gemma|Qwen/ });
      await expect(picker).toBeVisible({ timeout: 20000 });
      const welcome = page.getByRole('dialog').filter({ has: page.getByRole('heading', { name: /^(Preview|Pre-release|Предварительная версия)$/i }) });
      try {
        await welcome.waitFor({ state: 'visible', timeout: 6000 });
        await welcome.getByRole('button', { name: /^(Continue|Продолжить)$/ }).click();
        await expect(welcome).toBeHidden();
      } catch (error) {
        if (error.name !== 'TimeoutError' || await welcome.isVisible()) throw error;
      }
      const menu = page.locator('[data-model-menu]');
      const radios = menu.getByRole('menuitemradio');
      async function open(cell) {
        await picker.click().catch(async error => {
          const dialogs = page.getByRole('dialog');
          console.error('Synthetic dialogs:', await dialogs.getByRole('heading').allTextContents(), await dialogs.getByRole('button').allTextContents());
          throw error;
        });
        await menu.getByRole('menuitem', { name: cell }).click().catch(async error => {
          console.error('Synthetic menu cells:', await menu.getByRole('menuitem').allTextContents());
          throw error;
        });
      }
      async function efforts(names) {
        await expect(radios).toHaveText(names);
        assert(await menu.evaluate(element => {
          const box = element.getBoundingClientRect();
          return box.left >= -1 && box.right <= innerWidth + 1;
        }));
      }
      const modelMenu = /^(Model|\u041c\u043e\u0434\u0435\u043b\u044c)/i;
      await open(modelMenu);
      const count = role === 'admin' ? 5 : 3;
      for (const name of modelNames.slice(0, count)) await expect(radios.filter({ hasText: name })).toHaveCount(1);
      for (const name of modelNames.slice(count)) await expect(radios.filter({ hasText: name })).toHaveCount(0);
      await radios.filter({ hasText: 'Gemma 31B' }).click();
      await expect(picker).toContainText('Gemma 31B');
      await open(effortMenu);
      await efforts([defaultLabel, 'Off', 'On']);
      await radios.filter({ hasText: /^Off$/ }).click();
      await expect(picker).toContainText('Off');
      await open(modelMenu);
      await radios.filter({ hasText: 'Qwen 27B' }).click();
      await expect(picker).toContainText('Qwen 27B');
      await open(effortMenu);
      await efforts([defaultLabel, 'Off', 'Low', 'Medium', 'Xhigh']);
      await radios.filter({ hasText: /^Xhigh$/ }).click();
      await expect(picker).toContainText('Xhigh');
      if (role === 'admin') {
        await open(modelMenu);
        await radios.filter({ hasText: 'Qwen4 256K' }).click();
        await expect(picker).toContainText('Qwen4 256K');
        await open(effortMenu);
        await efforts([defaultLabel, 'Off', 'Low', 'Medium', 'High', 'Xhigh', 'Max']);
      }
      console.log(JSON.stringify({ role, width, models: count, picker: 'verified', sentPrompts: 0 }));
      await page.close();
    }
  } finally {
    await browser?.close();
    for (const peer of peers) peer.kill();
    bridge.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
