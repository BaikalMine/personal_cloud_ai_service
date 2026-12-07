const {chromium,expect}=require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');
const fs=require('node:fs/promises');

(async()=>{
  const browser=await chromium.launch({headless:true,args:['--no-sandbox']}),errors=[];
  let page;
  try{
    page=await browser.newPage({viewport:{width:390,height:844},hasTouch:true,locale:'ru-RU',ignoreHTTPSErrors:true});
    page.on('pageerror',error=>errors.push(error.message));
    await page.goto(process.env.HARNESS_UI_TEST_URL||'http://gateway-fixture:3089/harness/');
    const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});
    await expect(welcome).toBeVisible({timeout:15000});await welcome.click();
    await page.locator('button.gateway-harness-menu').click();
    if (!(await page.getByText('Настройки',{exact:true}).isVisible())) {
      await page.getByText('Ещё',{exact:true}).last().click();
    }
    await page.getByText('Настройки',{exact:true}).click();
    const dialog=page.getByRole('dialog');
    await dialog.getByText('Детали работы',{exact:true}).locator('..').locator('..').getByRole('button').click();
    await page.getByRole('menuitem',{name:'Полностью',exact:true}).click();
    await dialog.getByRole('button',{name:'Закрыть',exact:true}).click();
    if(await page.locator('.gateway-harness-menu[aria-expanded=true]').isVisible())await page.locator('[data-sidebar-mask]').click({position:{x:5,y:5}});
    await page.locator('input[type=file]').setInputFiles({name:'protocol-fixture.txt',mimeType:'text/plain',buffer:Buffer.from('Isolated native tool presentation verification.')});
    await page.locator('[data-composer-input]').fill('Generate one neutral vase photograph with krea_ultra.');
    await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
    const thinking=page.locator('[data-variant="think"][data-state="running"]').last();
    await expect(thinking).toHaveAttribute('data-expanded','true',{timeout:45000});
    await expect(thinking).toContainText('Synthetic reasoning for image delivery.');
    await thinking.getByRole('button',{name:/Рассуждения/}).click();
    await expect(thinking).not.toHaveAttribute('data-expanded','true');
    await expect(page.getByText('Какую модель Krea2 использовать для этого задания?',{exact:true})).toBeVisible({timeout:45000});
    await page.getByRole('radio').first().click();
    await page.getByRole('button',{name:'Отправить',exact:true}).click();
    await expect(thinking).toHaveAttribute('data-expanded','true',{timeout:45000});
    await expect(page.locator('[data-gateway-presentation-recovered]')).toBeVisible({timeout:45000});
    await expect(page.locator('[data-gateway-presentation-recovered]')).toContainText('Изображение готово');
    await expect(page.locator('[data-conversation-content]')).not.toContainText('<tool_code>');
    await expect(page.locator('[data-gateway-generated-image]').last()).toBeVisible();
    const metrics=await(await page.request.get('http://harness-fixture:3099/metrics')).json();
    expect(metrics.generations).toBe(1);expect(metrics.lifecycle.filter(x=>x==='image')).toHaveLength(1);
    for(const width of [360,390,430,1440]){
      await page.setViewportSize({width,height:width===1440?1000:844});
      expect(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1)).toBe(false);
    }
    await page.setViewportSize({width:390,height:844});
    const notice=page.locator('[data-gateway-presentation-recovered]');
    await notice.scrollIntoViewIfNeeded();await page.screenshot({path:'/qa/ultra-protocol-mobile.png'});
    await notice.getByRole('button',{name:'Открыть изображение',exact:true}).click();
    await expect(page.locator('[data-gateway-image-viewer]')).toBeVisible();
    await expect.poll(()=>page.locator('[data-gateway-image-viewer] img').evaluate(image=>image.naturalWidth)).toBeGreaterThan(0);
    await page.locator('[data-gateway-image-viewer]').getByRole('button',{name:'Закрыть',exact:true}).click();
    await page.reload();
    await expect(page.locator('[data-gateway-presentation-recovered]')).toBeVisible({timeout:15000});
    await expect(page.locator('[data-conversation-content]')).not.toContainText('<tool_code>');
    const savedThinking=page.locator('[data-variant="think"]').last();
    await fs.writeFile('/qa/ultra-protocol-reloaded.html',await page.content());
    await expect(savedThinking).toBeVisible();
    await savedThinking.locator('[data-disclosure-row]').click();
    await expect(savedThinking).toHaveAttribute('data-expanded','true');
    await expect(savedThinking).toContainText('Synthetic reasoning remains available');
    expect((await(await page.request.get('http://harness-fixture:3099/metrics')).json()).generations).toBe(1);
    expect(errors).toEqual([]);
    await fs.writeFile('/qa/ultra-protocol-report.json',JSON.stringify({ok:true,metrics,errors},null,2));
    console.log('Protocol presentation passed: reasoning streams visibly in full mode, manual collapse works, known PNG recovery never executes printed code, original viewer works and reload causes no extra generation.');
  }catch(error){
    await page?.screenshot({path:'/qa/ultra-protocol-failure.png'}).catch(()=>{});
    await fs.writeFile('/qa/ultra-protocol-errors.json',JSON.stringify({errors,error:String(error)},null,2));
    throw error;
  }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
