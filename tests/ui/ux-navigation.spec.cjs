const {test, expect} = require('@playwright/test');
const {settlePage, chooseWorkflow, assertNoViewportOverflow} = require('./helpers.cjs');

test('motion inputs lead to their own upload controls and disappear for standard video', async ({page}) => {
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="minimax-h3-video"]').click();
  await chooseWorkflow(page, 'minimax-h3-motion');
  for (const id of ['source-image','minimax-video-file']) {
    await page.locator('#studio-motion-inputs [aria-controls="' + id + '"]').click();
    await expect(page.locator('#'+id)).toBeFocused();
    await expect(page.locator('#'+id)).toBeInViewport();
  }
  await chooseWorkflow(page, 'minimax-h3-video');
  await expect(page.locator('#studio-motion-inputs')).toBeHidden();
});

test('photo editing leads to the missing source without submitting a job', async ({page}) => {
  const submitted = [];
  page.on('request', r => { if (r.url().includes('/generate/run')) submitted.push(r.url()); });
  await page.goto('/preview/generate');
  await settlePage(page);
  await page.locator('[data-workflow-id="image-to-image"]').click();
  const launch = page.locator('#generation-submit');
  await expect(launch).toHaveText('Добавить фото');
  await launch.click();
  await expect(page.locator('#source-image')).toBeFocused();
  await expect(page.locator('#studio-photo-required')).toBeInViewport();
  await page.locator('[data-image-slot="1"] [data-gallery-image-picker-open]').click();
  await page.getByRole('button', {name:'Выбрать AI-Gateway-Krea2-product.png', exact:true}).click();
  await expect(launch).toHaveText('Создать');
  await expect(page.locator('#studio-photo-required')).toBeHidden();
  expect(submitted).toEqual([]);
});

test('catalog reset keeps the selected kind and removes dead pagination', async ({page}) => {
  const calls = [];
  await page.route('**/models/api/catalog?**', r => {
    const query = new URL(r.request().url()).searchParams;
    calls.push([query.get('kind'),query.get('q')]);
    return r.fulfill({json:{items:[],pages:1,total:0,page:1}});
  });
  await page.goto('/preview/model-library');
  await settlePage(page);
  await page.locator('.model-kinds label').last().click();
  await page.locator('[data-filters] [name=q]').fill('no matches');
  await page.locator('[data-filters] [type=submit]').click();
  await expect(page.locator('.model-pagination')).toBeHidden();
  await page.getByRole('button',{name:'Очистить поиск'}).click();
  await expect.poll(()=>calls.at(-1)).toEqual(['checkpoints','']);
  await expect(page.locator('[data-filters] [name=q]')).toBeFocused();
  await assertNoViewportOverflow(page);
});

test('LoRA suggests a trigger but never overwrites a manual choice', async ({page}) => {
  await page.goto('/preview/lora-training?new=1');
  await settlePage(page);
  const title = page.locator('[name=name]'), trigger = page.locator('[name=trigger_word]');
  await title.fill('Портрет Анны');
  await expect(trigger).toHaveValue('portret_anny');
  await trigger.fill('custom');
  await title.fill('Портрет Светы');
  await expect(trigger).toHaveValue('custom');
  await expect(page.locator('[name=output_name]')).toHaveValue('portret_svety');
});

test('admin search jumps to the actual section below the toolbar', async ({page}) => {
  await page.goto('/preview/metrics');
  await settlePage(page);
  await page.locator('.workspace-topbar [data-workspace-find]').click();
  const finder = page.locator('.workspace-finder');
  await expect(finder.locator('strong').first()).toHaveText('На этой странице');
  await finder.getByRole('button',{name:'Последние ошибки',exact:true}).click();
  const target = page.getByRole('heading',{name:'Последние ошибки',exact:true});
  await expect(target).toBeFocused();
  await expect(target).toBeInViewport();
  expect((await target.boundingBox()).y).toBeGreaterThanOrEqual((await page.locator('.workspace-topbar').boundingBox()).height);
});

test('Detailer sizing matches the server grid, orientation and aspect rules', () => {
  const {plan} = require('../../internal/gateway/static/generation-output.js');
  const output = (width,height,quality) => plan({family:'minimax_h3',videoSize:{width,height},
    values:{video_v12_detailer:true, video_v12_detailer_quality:quality}}).final;
  expect(output(704,1280,1080)).toEqual({width:1080,height:1920});
  expect(output(1280,704,1440)).toEqual({width:2560,height:1440});
  expect(output(704,1088,1080)).toEqual({width:1080,height:1668});
});
