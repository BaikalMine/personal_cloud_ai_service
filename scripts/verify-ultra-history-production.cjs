const { chromium, expect } = require('@playwright/test');
const { writeFile } = require('node:fs/promises');
const path = require('node:path');
const assert = require('node:assert/strict');

(async()=>{
  const base='https://ai.neurodock.ru', id=process.env.ULTRA_HISTORY_JOB;
  const release=process.env.ULTRA_HISTORY_RELEASE;
  assert.match(id,/^[a-f0-9-]{36}$/);assert.match(release,/^[a-z0-9-]+$/);
  const folder=path.resolve(__dirname,'../artifacts/production-release-'+release);
  const browser=await chromium.launch({headless:true}), report=[];
  try {
    for(const width of [1440,390]) {
      const context=await browser.newContext({viewport:{width,height:900},colorScheme:'dark'});
      await context.addCookies([{name:'gateway_session',value:process.env.GATEWAY_VERIFY_SESSION,url:base}]);
      const page=await context.newPage(), errors=[];
      page.on('pageerror',error=>errors.push(error.message));
      await page.route('**/*',route=>{
        const request=route.request(),url=new URL(request.url());
        if(url.origin!==base || !['GET','HEAD'].includes(request.method()))return route.abort();
        return route.continue();
      });
      const list=await page.goto(`${base}/admin/harness-ultra?q=${id}`);
      assert.equal(list.status(),200);
      await expect(page.locator('.ultra-row[href]')).toHaveCount(1);
      await expect(page.locator(`a[href="/admin/harness-ultra/${id}"]`)).toBeVisible();
      await page.screenshot({path:path.join(folder,`history-list-${width}.png`),fullPage:true});
      await page.locator(`a[href="/admin/harness-ultra/${id}"]`).click();
      await expect(page.locator('.ultra-media-grid img')).toBeVisible();
      await expect.poll(()=>page.locator('.ultra-media-grid img').evaluate(image=>image.naturalWidth),{timeout:15000}).toBeGreaterThan(0);
      await page.screenshot({path:path.join(folder,`history-detail-${width}.png`),fullPage:true});
      await page.locator('[data-ultra-image]').first().click();
      await expect(page.locator('[data-ultra-viewer]')).toBeVisible();
      await page.getByRole('button',{name:'Увеличить',exact:true}).click();
      await page.getByRole('button',{name:'Закрыть изображение',exact:true}).click();
      await page.getByRole('link',{name:'Обновить историю',exact:true}).click();
      await expect(page.locator('[data-ultra-read-status]')).toHaveText('Обновлено');
      const output=await context.request.get(`${base}/admin/harness-ultra/${id}/outputs/0?download=1`);
      assert.equal(output.status(),200);assert.match(output.headers()['content-disposition'],/^attachment;/);
      const png=await output.body();assert.equal(png.subarray(0,8).toString('hex'),'89504e470d0a1a0a');
      assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1),false);
      assert.deepEqual(errors,[]);
      report.push({width,list:200,detail:200,download:200,viewer:true,refresh:true,browser_errors:0,overflow:false});
      await context.close();
    }
    const anonymous=await browser.newContext();
    const denied=await anonymous.request.get(`${base}/admin/harness-ultra/${id}/outputs/0`,{maxRedirects:0});
    assert([302,303,401,403].includes(denied.status()));
    await anonymous.close();
    await writeFile(path.join(folder,'history-production-verification.json'),JSON.stringify({ok:true,report,anonymous_denied:true},null,2));
    console.log(JSON.stringify({ok:true,report,anonymous_denied:true}));
  }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
