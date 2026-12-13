const { test, expect } = require('@playwright/test');
const { settlePage } = require('./helpers.cjs');
const { installFrozenAssets } = require('./frozen-assets.cjs');
test.beforeEach(async ({page}) => installFrozenAssets(page));

async function mount(page, single = false) {
  await page.goto('/preview/generate');
  await settlePage(page);
  if (page.viewportSize().width < 900) await page.locator('#studio-result-tab').click();
  await page.evaluate(single => {
    const source = document.querySelector('[data-preview-output]').dataset.previewOutput;
    window.carouselOpened = [];
    const view = window.AIGatewayGeneration.results.createView({
      documentRef: document, windowRef: window,
      viewer: { open: media => window.carouselOpened.push(media.filename), wireVideoPreview() {} },
      downloadURL: url => url, sensitiveContent: { reveal: node => Boolean(node.closest('.sensitive-media')) },
    });
    const media = Array.from({length: single ? 1 : 7}, (_, i) => ({
      filename: `photo-${i + 1}.png`, media_type: 'image',
      url: i === 6 ? '/sensitive-must-not-load.png' : source,
      sensitive: i === 6,
    }));
    document.body.classList.remove('show-sensitive-content');
    view.outputs(media);
  }, single);
}

for (const theme of ['dark', 'light']) test(`photo carousel navigation and privacy in ${theme}`, async ({page}, info) => {
  await page.emulateMedia({colorScheme: theme});
  const errors = [], sensitiveRequests = [];
  page.on('pageerror', error => errors.push(error.message));
  page.on('request', request => { if (request.url().includes('sensitive-must-not-load')) sensitiveRequests.push(request.url()); });
  await mount(page);
  const carousel = page.locator('#generation-output-grid .generation-photo-carousel');
  const counter = carousel.locator('.generation-photo-counter');
  const visible = carousel.locator('.generation-photo-stage .generation-output:not([hidden])');
  await expect(carousel).toBeVisible();
  await expect(visible).toHaveCount(1);
  await expect(counter).toHaveText('1 / 7');
  await expect(carousel.getByRole('button', {name:'Предыдущее фото',exact:true})).toBeDisabled();
  await expect(visible.locator('img')).toHaveJSProperty('complete',true);
  expect(await visible.locator('img').evaluate(img=>img.naturalWidth)).toBeGreaterThan(0);
  const size = await carousel.locator('.generation-output-preview:visible').boundingBox();
  await carousel.getByRole('button',{name:'Следующее фото',exact:true}).click();
  await expect(counter).toHaveText('2 / 7');
  await expect(visible.locator('a[download]')).toHaveAttribute('download','photo-2.png');
  await visible.locator('.generation-output-preview').click();
  expect(await page.evaluate(()=>window.carouselOpened)).toEqual(['photo-2.png']);
  await carousel.getByRole('button',{name:'Фото 4',exact:true}).click();
  await expect(counter).toHaveText('4 / 7');
  await page.keyboard.press('ArrowLeft');
  await expect(counter).toHaveText('3 / 7');
  await visible.locator('.generation-output-preview').evaluate(el => {
    el.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true,pointerId:1,isPrimary:true,button:0,clientX:100,clientY:100}));
    el.dispatchEvent(new PointerEvent('pointerup',{bubbles:true,pointerId:1,isPrimary:true,button:0,clientX:200,clientY:108}));
  });
  await expect(counter).toHaveText('4 / 7');
  await visible.locator('.generation-output-preview').evaluate(el => {
    el.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true,pointerId:1,isPrimary:true,button:0,clientX:200,clientY:100}));
    el.dispatchEvent(new PointerEvent('pointerup',{bubbles:true,pointerId:1,isPrimary:true,button:0,clientX:100,clientY:108}));
  });
  await expect(counter).toHaveText('3 / 7');
  expect((await carousel.locator('.generation-output-preview:visible').boundingBox()).height).toBe(size.height);
  await expect(carousel.locator('.generation-photo-stage')).toHaveCSS('touch-action','pan-y pinch-zoom');
  await carousel.getByRole('button',{name:'Фото 7',exact:true}).click();
  await expect(counter).toHaveText('7 / 7');
  await expect(carousel.getByRole('button',{name:'Следующее фото',exact:true})).toBeDisabled();
  await expect(visible.locator('img')).not.toHaveAttribute('src');
  expect(sensitiveRequests).toEqual([]);
  await carousel.getByRole('button',{name:'Фото 1',exact:true}).click();
  await carousel.scrollIntoViewIfNeeded();
  await page.screenshot({path:info.outputPath('photo-carousel.png')});
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
  expect(errors).toEqual([]);
});

test('single photo keeps the existing result view', async ({page})=>{
  await mount(page,true);
  await expect(page.locator('#generation-output-grid > .generation-output')).toHaveCount(1);
  await expect(page.locator('.generation-photo-carousel')).toHaveCount(0);
});
