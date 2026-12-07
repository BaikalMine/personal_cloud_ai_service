const { chromium, expect } = require('@playwright/test');
const { mkdir, writeFile } = require('node:fs/promises');
const { join } = require('node:path');

(async () => {
  const base = process.env.ULTRA_HISTORY_BASE || 'http://127.0.0.1:18098';
  const directory = join(__dirname, '..', 'artifacts', 'ultra-history-qa');
  await mkdir(directory, { recursive: true });
  const browser = await chromium.launch({ headless: true });
  const failures = [];
  try {
    for (const [name, width, height] of [['desktop',1440,1000],['mobile',390,844]]) {
      const context = await browser.newContext({ viewport: { width, height }, colorScheme: 'dark', hasTouch: name === 'mobile' });
      const page = await context.newPage();
      page.on('pageerror', error => failures.push(error.message));
      await page.goto(base+'/admin/harness-ultra');
      await expect(page.locator('.ultra-row[href]')).toHaveCount(3);
      const overflow = () => page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1);
      if (await overflow()) failures.push(name+': list overflow');
      await page.screenshot({ path: join(directory, name+'-list.png'), fullPage: true });
      await page.getByLabel('Статус', { exact: true }).selectOption('failed');
      await page.getByRole('button', { name: 'Найти', exact: true }).click();
      await expect(page.locator('.ultra-row[href]')).toHaveCount(1);
      await page.locator('.ultra-row[href]').click();
      await expect(page.getByRole('heading', { name: 'Результат', exact: true })).toBeVisible();
      if (await overflow()) failures.push(name+': failed detail overflow');
      await page.screenshot({ path: join(directory, name+'-failed.png'), fullPage: true });
      await page.goto(base+'/admin/harness-ultra/10000000-0000-4000-8000-000000000001');
      await expect(page.locator('.ultra-image img')).toBeVisible();
      await expect(page.locator('.ultra-image img')).toHaveJSProperty('naturalWidth',1536);
      if (await overflow()) failures.push(name+': detail overflow');
      await page.screenshot({ path: join(directory, name+'-detail.png'), fullPage: true });
      await page.locator('[data-ultra-image]').click();
      await expect(page.locator('[data-ultra-viewer]')).toBeVisible();
      await expect(page.locator('.gallery-viewport-media')).toHaveJSProperty('naturalWidth',1536);
      const initial = await page.locator('[data-zoom-value]').textContent();
      await page.getByRole('button',{name:'Увеличить',exact:true}).click();
      if (initial === await page.locator('[data-zoom-value]').textContent()) failures.push(name+': zoom did not change');
      await page.screenshot({ path: join(directory, name+'-zoom.png') });
      await page.getByRole('button',{name:'Закрыть изображение',exact:true}).click();
      await expect(page.locator('[data-ultra-viewer]')).not.toBeVisible();
      await page.getByRole('link',{name:'Обновить историю',exact:true}).click();
      await expect(page.locator('[data-ultra-read-status]')).toHaveText('Обновлено');
      let failImage = true;
      await page.route('**/outputs/0',route=>{ if(failImage){failImage=false;return route.fulfill({status:503,body:'temporary image failure'});}return route.continue(); });
      await page.reload();
      await expect(page.locator('.ultra-image')).toHaveText('Изображение недоступно');
      await page.getByRole('link',{name:'Обновить историю',exact:true}).click();
      await expect(page.locator('.ultra-media-grid img')).toHaveJSProperty('naturalWidth',1536);
      await page.unroute('**/outputs/0');
      await page.goto(base+'/admin/harness-ultra?q=empty');
      await expect(page.getByText('Заданий не найдено',{exact:true})).toBeVisible();
      await page.screenshot({ path: join(directory, name+'-empty.png'), fullPage: true });
      await page.goto(base+'/admin/harness-ultra?q=unavailable');
      await expect(page.getByText(/История Harness Ultra временно недоступна/)).toBeVisible();
      await expect(page.getByRole('link',{name:'Повторить',exact:true})).toBeVisible();
      await page.screenshot({ path: join(directory, name+'-unavailable.png'), fullPage: true });
      await context.close();
    }
    await writeFile(join(directory,'verification.json'),JSON.stringify({ok:!failures.length,failures},null,2));
    expect(failures).toEqual([]);
    console.log('Desktop/mobile history, filters, detail, zoom, refresh, empty and failure states passed.');
  } finally {
    await browser.close();
    if (base==='http://127.0.0.1:18098') await fetch(base+'/stop').catch(()=>{});
  }
})().catch(error=>{console.error(error);process.exitCode=1;});
