const {chromium,expect}=require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');

(async()=>{
  const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
  try{
    const page=await browser.newPage({viewport:{width:390,height:844},isMobile:true,hasTouch:true,locale:'ru-RU',colorScheme:'dark'});
    page.on('pageerror',error=>console.error('Test page:',error.message));
    page.on('response',response=>{if(response.status()>=400) console.error('Test HTTP:',response.status(),new URL(response.url()).pathname);});
    const url='http://gateway-fixture:3089/harness/';
    await expect.poll(async()=>{try{return (await page.request.get(url)).status()}catch{return 0}},
      {timeout:30000}).toBe(200);
    await page.goto(url);
    await page.locator('body[data-gateway-harness]').waitFor({timeout:30000});
    const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});
    await page.waitForTimeout(800);
    if(await welcome.isVisible()) await welcome.click();
    const composer=page.locator('[data-composer-input]');
    async function send(text,reply){
      await expect(composer).toHaveAttribute('contenteditable','true',{timeout:20000});
      await composer.click();
      await page.keyboard.insertText(text);
      const submit=page.getByRole('button',{name:'Отправить сообщение',exact:true});
      try { await submit.click({timeout:12000}); }
      catch(error) { await page.screenshot({path:'/qa/chat-memory-qa-only-debug.png'}); throw error; }
      await expect(page.getByText(reply,{exact:true})).toBeVisible({timeout:30000});
    }
    await send('QA_CHAT_MEMORY_SNAPSHOT remember','Synthetic snapshot received.');
    await page.getByRole('tab',{name:'Контекст',exact:true}).click();
    const row=page.getByRole('button').filter({hasText:/chat_memory/}).last();
    await expect(row).toBeVisible();
    await row.click();
    await expect(page.getByText(/untrusted_chat_memory.*Ceramic bookmark fixture/).last()).toBeVisible();
    await page.screenshot({path:'/qa/chat-memory-runtime-mobile.png'});
    await page.setViewportSize({width:1400,height:900});
    await expect(page.getByText(/untrusted_chat_memory.*Ceramic bookmark fixture/).last()).toBeVisible();
    await page.screenshot({path:'/qa/chat-memory-runtime-desktop.png'});
    await page.getByRole('tab',{name:'Чат',exact:true}).click();
    await send('Не используй мою память. QA_CHAT_MEMORY_SNAPSHOT check','Synthetic snapshot absent.');
  } finally { await browser.close(); }
})().catch(error=>{console.error(error);process.exitCode=1;});
