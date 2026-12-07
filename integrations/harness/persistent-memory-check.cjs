const {chromium,expect}=require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');
(async()=>{
 const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
 try{
  const page=await browser.newPage({viewport:{width:390,height:844},isMobile:true,hasTouch:true,locale:'ru-RU'});
  await page.goto('http://gateway-fixture:3089/harness/');await page.locator('body[data-gateway-harness]').waitFor();await page.waitForTimeout(1200);
  const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});if(await welcome.isVisible())await welcome.click();
  await page.locator('input[type=file]').first().setInputFiles({name:'fixture.txt',mimeType:'text/plain',buffer:Buffer.from('Synthetic data.')});
  await page.waitForTimeout(1200);
  const composer=page.locator('[data-composer-input]'), send=page.getByRole('button',{name:'Отправить сообщение',exact:true});
  await composer.fill('memory-save-fixture');await expect(composer).toContainText('memory-save-fixture');await send.click();
  await expect(page.getByText('Memory fixture success.',{exact:true}).first()).toBeVisible({timeout:30000});
  await composer.fill('memory-recall-fixture');await send.click();
  await expect(page.getByText('Memory fixture success.',{exact:true})).toHaveCount(2,{timeout:30000});
  await page.getByRole('tab',{name:'Память чата',exact:true}).click();
  const facts=page.locator('.gateway-chat-memory-facts');
  await expect(facts.getByText('synthetic-memory-fact',{exact:true})).toBeVisible({timeout:20000});
  await expect(page.getByText('Резюме после сжатия',{exact:true})).toBeVisible();
  await facts.getByRole('button',{name:'Удалить',exact:true}).click();
  await facts.getByRole('button',{name:'Удалить факт',exact:true}).click();
  await expect(facts.getByText('synthetic-memory-fact',{exact:true})).toHaveCount(0);
  console.log('Synthetic chat memory save, recall, UI listing and deletion succeeded.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1});
