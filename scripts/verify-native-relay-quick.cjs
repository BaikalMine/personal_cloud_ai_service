// Local production preflight only. Never submit a job or restore a user's draft.
const assert = require('node:assert/strict');
const { chromium } = require('@playwright/test');
const { chooseWorkflow } = require('../tests/ui/helpers.cjs');

async function main() {
  const origin = 'http://127.0.0.1:8090';
  const username = process.env.RELAY_SMOKE_LOGIN, password = process.env.RELAY_SMOKE_PASSWORD;
  if (!username || !password) throw Error('Missing smoke login');
  delete process.env.RELAY_SMOKE_LOGIN;
  delete process.env.RELAY_SMOKE_PASSWORD;
  const browser = await chromium.launch({channel:'chrome',headless:true});
  const context = await browser.newContext({serviceWorkers:'block'});
  const api = context.request;
  let csrf;
  try {
    const auth = await api.post(origin+'/login', {headers:{Origin:origin},form:{login:username,password},maxRedirects:0});
    assert.ok([302,303].includes(auth.status()), 'Gateway login did not complete');
    const page = await context.newPage();
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      if (url.origin !== origin || route.request().method() !== 'GET') return route.abort();
      if (url.pathname === '/generate/draft') return route.fulfill({status:404,json:{}});
      if (url.pathname.startsWith('/static/') || ['/generate','/generate/capabilities'].includes(url.pathname)) return route.continue();
      return route.fulfill({status:200,json:{}});
    });
    await page.goto(origin+'/generate?draft=none');
    csrf = await page.locator('#generation-form [name="csrf"]').inputValue();
    await chooseWorkflow(page,'krea2-pro');
    const selector = page.locator('[name="krea_pro_upscaler"]');
    assert.equal(await selector.inputValue(),'none');
    assert.deepEqual(await selector.locator('option:not([hidden])').evaluateAll(xs => xs.map(x=>x.value)),['none','relay']);
    assert.equal(await page.locator('[name="krea_pro_upscale"],[data-krea-pro-toggle="4046"]').count(),0);
    const scales = await page.locator('[name="krea_pro_relay_scale"] option').evaluateAll(xs=>xs.map(x=>Number(x.value)));
    assert.deepEqual(scales,[2,4]);
    const form={csrf,model:await page.locator('#generation-model').inputValue(),template_id:'text-to-image',
      generation_workflow:'krea2-pro',positive_prompt:'Blue ceramic cup on a neutral table.',seed:'42',
      width:'768',height:'1024',aspect_ratio:'custom',steps:'10',cfg:'2',denoise:'1',sampler:'euler',scheduler:'simple',
      loras_configured:'true',krea_pro_mode:'text',krea_pro_match_source:'false',krea_pro_settings:'{}'};
    for (const scale of [1,...scales]) {
      const values=scale===1?form:{...form,krea_pro_upscaler:'relay',krea_pro_relay_scale:String(scale)};
      const plan=await page.evaluate(v=>window.AIGatewayGeneration.output.plan({family:'krea2',templateID:'text-to-image',values:v}),values);
      assert.deepEqual([plan.base.width,plan.base.height,plan.final.width,plan.final.height],[768,1024,768*scale,1024*scale]);
      const response=await api.post(origin+'/generate/preflight',{headers:{Origin:origin},form:values});
      const result=await response.json();
      if (!response.ok() || !result.ok) throw Error('Quick preflight rejected '+scale+'x: '+ (result.checks||[]).filter(x=>x.level==='error').map(x=>x.message).join('; ').slice(0,400));
      console.log('quick preflight OK: '+(scale===1?'default/native':'Relay '+scale+'x')+' '+plan.final.width+'x'+plan.final.height);
    }
    const legacy=await api.post(origin+'/generate/preflight',{headers:{Origin:origin},form:{...form,krea_pro_upscaler:'vosr'}});
    const rejected=await legacy.json();
    assert.equal(rejected.ok,false);
    assert.ok(rejected.checks.some(x=>x.message?.includes('VOSR2')));
    console.log('legacy VOSR rejected; no jobs submitted');
  } finally {
    try { if (csrf) await api.post(origin+'/logout',{headers:{Origin:origin},form:{csrf},maxRedirects:0}); }
    finally { await browser.close(); }
  }
}
main().catch(e=>{console.error(e.message);process.exitCode=1});
