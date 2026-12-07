const {chromium,expect}=require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');
(async()=>{
 const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
 try{
  const page=await browser.newPage({viewport:{width:390,height:844},isMobile:true,hasTouch:true,locale:'ru-RU'});
  await page.goto('http://gateway-fixture:3089/harness/');await page.locator('body[data-gateway-harness]').waitFor();await page.waitForTimeout(1200);
  const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});if(await welcome.isVisible())await welcome.click();
  await page.locator('input[type=file]').first().setInputFiles({name:'fixture.txt',mimeType:'text/plain',buffer:Buffer.from('synthetic')});await page.waitForTimeout(1200);
  const composer=page.locator('[data-composer-input]'),send=page.getByRole('button',{name:'Отправить сообщение',exact:true});
  async function ask(){await composer.fill('search-fixture: найди synthetic search example в интернете');await expect(composer).toContainText('search-fixture');await send.click();await expect(page.getByText(/Вы сами попросили выполнить этот поиск/)).toBeVisible({timeout:30000});}
  const count=async()=>(await(await page.request.get('http://gateway-search:8080/metrics')).json()).calls;
  await ask();expect(await count()).toBe(0);await page.screenshot({path:'/qa/approved-search-mobile.png'});
  await page.getByRole('radio',{name:/Не искать/}).click();await page.getByRole('button',{name:/^(Отправить|Submit)$/}).click();
  await expect(page.getByText('Search fixture denied.',{exact:true})).toBeVisible({timeout:30000});expect(await count()).toBe(0);
  await ask();expect(await count()).toBe(0);await page.getByRole('radio',{name:/Да, искать/}).click();await page.getByRole('button',{name:/^(Отправить|Submit)$/}).click();
  await expect(page.getByText('Search fixture success.',{exact:true})).toBeVisible({timeout:30000});expect(await count()).toBe(1);
  console.log('Manual denial sent zero requests; approval sent exactly one matching search.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1});
