const {chromium}=require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
 try{
  const page=await browser.newPage({viewport:{width:1280,height:900}});
  const errors=[];page.on('pageerror',e=>errors.push(e.message));
  await page.goto('http://127.0.0.1:8096/harness/',{waitUntil:'domcontentloaded'});
  await page.waitForTimeout(2500);
  const welcome=page.getByRole('button',{name:/^(Continue|Продолжить)$/});if(await welcome.isVisible())await welcome.click();
  await page.waitForTimeout(1500);
  await page.getByText('Memory System',{exact:true}).click();
  await page.waitForTimeout(1500);
  console.log((await page.locator('body').innerText()).slice(0,3000));
  await page.screenshot({path:'/qa/mnemon-desktop.png'});
  await page.setViewportSize({width:390,height:844});await page.waitForTimeout(500);
  await page.screenshot({path:'/qa/mnemon-mobile.png'});
  assert.equal(errors.length,0,errors.join('\n'));
  console.log('Mnemon UI: no browser runtime errors');
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
