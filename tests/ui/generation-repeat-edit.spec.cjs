const { test, expect } = require('@playwright/test');
const { settlePage, assertNoViewportOverflow } = require('./helpers.cjs');
const id='job-image-completed';
const recipe = {parent_job_id:id,requires_inputs:false,assets:[],values:{template_id:'text-to-image',generation_workflow:'photoflow-krea2',model:'krea2:test',positive_prompt:'Original source prompt for editing',seed:'9223372036854775806'}};
const ready = () => ({source_id:id,state:'ready',seed:recipe.values.seed,confirmation:'test-only',expires_at:Date.now()+300000,source:{media:[]},warnings:[],assets:[],differences:[]});
async function card(page) {
  await page.goto('/preview/generate'); await settlePage(page);
  if(await page.locator('#studio-result-tab').isVisible()) await page.locator('#studio-result-tab').click();
  if(await page.locator('#generation-history-toggle').getAttribute('aria-expanded')==='false') await page.locator('#generation-history-toggle').click();
  await page.locator(`[data-recent-key="job:${id}"]`).click();
  return page.locator(".generation-single-view").filter({has: page.locator(`[data-job-id="${id}"]`)});
}
test.beforeEach(async({page})=>{
  await page.addInitScript(()=>{window.EventSource=class extends EventTarget{close(){}};});
  page.on('pageerror',error=>{throw error;});
});
test('repeat opens editable original values and does not dispatch GPU work',async({page},info)=>{
  const sends=[];
  await page.route('**/generate/jobs/retry',route=>route.fulfill({json:recipe}));
  page.on('request',r=>{if(r.method()==='POST'&&/\/generate\/(run|batches\/run|jobs\/repeat\/submit)$/.test(new URL(r.url()).pathname))sends.push(r.url());});
  const source=await card(page);
  await source.locator('.generation-single-view-dock').getByRole('button',{name:'Повторить Изменить параметры',exact:true}).click();
  await expect(page.locator('#generation-job-source')).toHaveAttribute('data-state','ready');
  await expect(page.locator('#positive-prompt')).toHaveValue(recipe.values.positive_prompt);
  await expect(page.locator('[name="seed"]:enabled')).toHaveValue(recipe.values.seed);
  await expect(page.locator('#generation-repeat')).not.toBeVisible();
  await page.locator('#positive-prompt').fill('An improved source prompt');
  expect(sends).toEqual([]);
  await assertNoViewportOverflow(page,'repeat editor');
  await page.screenshot({path:info.outputPath('repeat-editor.png')});
});
for(const state of ['ready','unverified']) test(`repeat immediately checks and dispatches the original recipe exactly once (${state})`,async({page},info)=>{
  let checks=0,sends=0;
  await page.route('**/generate/jobs/repeat/check',route=>{checks++;return route.fulfill({json:{...ready(),state}});});
  await page.route('**/generate/jobs/repeat/submit',route=>{sends++;const body=new URLSearchParams(route.request().postData());expect(body.get('source_job_id')).toBe(id);return route.fulfill({json:{accepted:true,source_id:id,request_id:body.get('client_request_id'),job_id:'repeat-child-123456789'}});});
  const source=await card(page);
  await page.locator('#generation-batch-viewer-more').click();
  await source.locator('.generation-single-view-details').getByRole('button',{name:'Повторить сразу',exact:true}).click();
  await expect(page.locator('#generation-repeat')).toHaveAttribute('data-phase','accepted');
  expect(checks).toBe(1);expect(sends).toBe(1);
  await assertNoViewportOverflow(page,'repeat immediately');
  await page.screenshot({path:info.outputPath('repeat-immediate.png')});
});
test('gallery default repeat opens studio while immediate repeat remains separate',async({page})=>{
  await page.route('**/generate/jobs/retry',route=>{const job=new URLSearchParams(route.request().postData()).get('job_id');return route.fulfill({json:{...recipe,parent_job_id:job}});});
  await page.goto('/preview/gallery'); await page.locator('[data-gallery-open]').first().click();
  await expect(page.locator('[data-gallery-lightbox-repeat-now]')).toBeVisible();
  await page.locator('[data-gallery-lightbox-repeat]').click();
  await expect(page.locator('#generation-job-source')).toHaveAttribute('data-state','ready');
  await expect(page.locator('#positive-prompt')).toHaveValue(recipe.values.positive_prompt);
});

test('saved job restores all photo roles plus video and audio without uploading again',async({page},info)=>{
  await page.goto('/preview/generate'); await settlePage(page);
  await page.getByRole('button',{name:/^Видео$/}).click();
  await page.locator('#minimax-video-mode label').filter({hasText:'По референсам'}).click();
  const values=await page.locator('#generation-form').evaluate(form=>Object.fromEntries([...new FormData(form)].filter(([,v])=>typeof v==='string')));
  Object.assign(values,{positive_prompt:'Use all saved references.',image_role_2:'wardrobe_object',image_role_4:'background',seed:'987654321'});
  const assets=[1,2,3,4].map(number=>({field:number===1?'input_image':`input_image_${number}`,id:`saved-image-${number}`,name:`Reference ${number}.png`,available:true,value:`users/preview/ref${number}.png`,url:'/preview/studio-result.jpg'}));
  assets.push({field:'input_audio',id:'saved-audio',name:'voice.wav',available:true,value:'users/preview/voice.wav',url:'/preview/task-video.mp4'},
    {field:'input_video',id:'saved-video',name:'motion.mp4',available:true,value:'users/preview/motion.mp4',url:'/preview/task-video.mp4'});
  await page.route('**/generate/jobs/retry',route=>route.fulfill({json:{parent_job_id:id,values,assets,requires_inputs:false}}));
  const writes=[];page.on('request',r=>{if(r.method()==='POST'&&/\/generate\/(upload\/|run$|jobs\/repeat\/submit)/.test(new URL(r.url()).pathname))writes.push(r.url());});
  await page.goto(`/preview/generate?edit_job=${id}`);
  await expect(page.locator('#generation-job-source')).toHaveAttribute('data-state','ready');
  for(let n=1;n<=4;n++) await expect(page.locator(`[data-image-slot="${n}"] [data-image-name]`)).toHaveText(`Reference ${n}.png`);
  await expect(page.locator('[data-image-slot="2"] [data-image-role]')).toHaveValue('wardrobe_object');
  await expect(page.locator('[data-image-slot="4"] [data-image-role]')).toHaveValue('background');
  await expect(page.locator('#minimax-video-name')).toHaveText('motion.mp4');
  await expect(page.locator('#minimax-audio-name')).toHaveText('voice.wav');
  expect(writes).toEqual([]);
  await assertNoViewportOverflow(page,'all source references');
  await page.screenshot({path:info.outputPath('repeat-references.png')});
});
