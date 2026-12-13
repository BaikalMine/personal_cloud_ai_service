const { test, expect } = require('@playwright/test');
const { chooseWorkflow, settlePage, installPreviewClock } = require('./helpers.cjs');

test('resizing both mobile viewports keeps the active prompt above the navigation', async ({page}) => {
  await page.setViewportSize({width:360,height:800});
  await page.goto('/preview/generate');
  await settlePage(page);
  const field = page.locator('#positive-prompt');
  await field.fill('Летний закат на море');
  await page.setViewportSize({width:360,height:440});
  await expect(page.locator('.workspace-mobile-nav')).toBeHidden();
  await expect.poll(() => field.evaluate(el => {
    const rect = el.getBoundingClientRect();
    return [rect.top + 10, rect.bottom - 10].every(y => document.elementFromPoint(rect.x + 30,y) === el);
  })).toBe(true);
  await page.setViewportSize({width:360,height:800});
  await field.blur();
  await expect(page.locator('.workspace-mobile-nav')).toBeVisible();
  await expect(field).toHaveValue('Летний закат на море');
});

test('quick effects share the full editor state without leaking into other workflows', async ({page}) => {
  await page.goto('/preview/generate');
  await settlePage(page);
  const quick=page.locator('.studio-quick-effects');
  await expect(quick).toBeHidden();
  await chooseWorkflow(page,'krea2-pro');
  const face=quick.getByRole('checkbox',{name:'Лицо'});
  await face.check();
  await expect(page.locator('[data-effects-count]')).toHaveText('1');
  await page.screenshot({path:test.info().outputPath('quick.jpg')});
  await page.locator('[data-dock-settings]').click();
  await expect(page.locator('[data-krea-pro-toggle="4013"]')).toBeChecked();
  await page.locator('[data-krea-pro-toggle="4014"]').check();
  await page.locator('#studio-settings-close').click();
  await expect(quick.getByRole('checkbox',{name:'Глаза'})).toBeChecked();
  await face.uncheck();
  const settings=await page.locator('[name=krea_pro_settings]').evaluate(i=>JSON.parse(new FormData(i.form).get(i.name)));
  expect(settings.enabled).toMatchObject({4013:false,4014:true});
  await chooseWorkflow(page,'photoflow-krea2');
  await expect(quick).toBeHidden();
});

test('laptop keeps the preview, launch action and settings accessible together', async ({page}) => {
  await page.setViewportSize({width:1200,height:680});
  await page.goto('/preview/generate');
  await settlePage(page);
  await chooseWorkflow(page,'krea2-pro');
  await page.locator('[data-dock-settings]').click();
  await page.locator('#studio-settings-processing').getByRole('button',{name:'Лицо',exact:true}).click();
  for (const selector of ['#generation-submit','.studio-result-surface','#studio-settings-close']) {
    await expect(page.locator(selector)).toBeInViewport({ratio:0.95});
  }
  await page.locator('#studio-settings [data-workspace-find]').click();
  for(const term of ['детейлер','резкость']){
    await page.locator('.workspace-finder input').fill(term);
    await expect(page.locator('.workspace-find-results button').first()).toBeVisible();
  }
  await page.keyboard.press('Escape');
  await page.locator('#studio-settings-close').click();
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await page.locator('[data-dock-settings]').click();
  await page.locator('[data-studio-settings-tab="lora"]').click();
  await expect.poll(()=>page.locator('.studio-settings-body').evaluate(e=>e.scrollWidth-e.clientWidth)).toBeLessThanOrEqual(1);
});

test('gallery: swipe at fit, pan when zoomed, back to grid, forward to last photo', async ({page,browserName}) => {
  test.skip(browserName!=='chromium', 'Chrome DevTools touch input');
  await page.setViewportSize({width:360,height:800});
  await installPreviewClock(page);
  await page.goto('/preview/tasks');
  await page.goto('/preview/gallery');
  await settlePage(page);
  const cd = await page.context().newCDPSession(page);
  await cd.send('Emulation.setTouchEmulationEnabled',{enabled:true});
  const swipe = async () => {
    for(let i=0;i<9;i++){
      await cd.send('Input.dispatchTouchEvent',{
        type:i===0?'touchStart':i===8?'touchEnd':'touchMove',
        touchPoints:i===8?[]:[{x:180,y:480-i*30}],
      });
    }
  };
  await page.locator('[data-gallery-item] [data-gallery-open]').first().click();
  const dialog=page.locator('#gallery-lightbox');
  const index=dialog.locator('[data-viewer-index]');
  await expect(index).toHaveText(/^1 \//);
  await expect.poll(()=>dialog.locator('img[data-gallery-lightbox-image]').evaluate(e=>e.naturalWidth)).toBeGreaterThan(0);
  await dialog.locator('[data-zoom="actual"]').click();
  await swipe();
  await expect(index).toHaveText(/^1 \//);
  await dialog.locator('[data-zoom="fit"]').click();
  await swipe();
  await expect(index).toHaveText(/^2 \//);
  await page.goBack();
  await expect(page).toHaveURL(/\/preview\/gallery$/);
  await expect(dialog).toBeHidden();
  await page.goForward();
  await expect(dialog).toBeVisible();
  await expect(index).toHaveText(/^2 \//);
});
