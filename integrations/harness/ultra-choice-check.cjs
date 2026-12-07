const {chromium,expect}=require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');
const fs=require('node:fs/promises');

(async()=>{
  const browser=await chromium.launch({headless:true,args:['--no-sandbox']}),errors=[];
  try{
    const page=await browser.newPage({viewport:{width:390,height:844},hasTouch:true,locale:'ru-RU'});
    page.on('pageerror',error=>errors.push(error.message));
    const baseline=await(await page.request.get('http://harness-fixture:3099/metrics')).json();
    await page.goto('http://gateway-fixture:3089/harness/');
    const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});
    await expect(welcome).toBeVisible({timeout:15000});
    await welcome.click();
    await expect(welcome).not.toBeVisible();
    await page.locator('input[type=file]').setInputFiles({name:'model-choice-fixture.txt',mimeType:'text/plain',buffer:Buffer.from('Isolated model-choice UI fixture.')});
    await expect(page.locator('[data-composer-input]')).toHaveAttribute('contenteditable','true');
    await page.locator('[data-composer-input]').fill('ultra-choice-fixture: create two ceramic cup photographs with krea_ultra.');
    await page.getByRole('button',{name:/^(Отправить сообщение|Send message)$/}).click();
    await expect(page.getByText('Какую модель Krea2 использовать для этого задания?',{exact:true})).toBeVisible({timeout:45000});
    const waiting=page.locator('[data-gateway-ultra-phase="awaiting_model"]');
    await expect(waiting).toBeVisible();
    await expect(waiting).toContainText('Ожидается выбор модели изображения');
    await expect(waiting.locator('.gateway-ultra-elapsed')).toContainText('Прошло');
    await page.getByRole('button',{name:'Закрыть панель. Её можно открыть из вызова инструмента',exact:true}).click();
    await expect(page.getByText('Какую модель Krea2 использовать для этого задания?',{exact:true})).not.toBeVisible();
    await waiting.getByRole('button',{name:'Выбрать модель изображения',exact:true}).click();
    await expect(page.getByText('Какую модель Krea2 использовать для этого задания?',{exact:true})).toBeVisible();
    await expect(page.getByRole('radio')).toHaveCount(6);
    for(const width of [360,390,430]){
      await page.setViewportSize({width,height:844});
      const geometry=await page.locator('[data-question-key]').evaluate(element=>{
        const card=element.querySelector('.Mbwy4a_card'),footer=element.querySelector('.Mbwy4a_footer');
        return {width:innerWidth,card:card.getBoundingClientRect().toJSON(),footer:footer.getBoundingClientRect().toJSON(),overflow:card.scrollWidth>card.clientWidth+1};
      });
      expect(geometry.card.x).toBeGreaterThanOrEqual(0);expect(geometry.card.right).toBeLessThanOrEqual(width+1);expect(geometry.overflow).toBe(false);
      expect(geometry.footer.right).toBeLessThanOrEqual(geometry.card.right+1);
      expect(geometry.footer.bottom).toBeLessThanOrEqual(geometry.card.bottom+1);
      expect(geometry.card.bottom).toBeLessThanOrEqual(845);
    }
    await page.setViewportSize({width:390,height:844});
    await page.getByRole('radio').last().click();
    await expect(page.getByRole('radio').last()).toHaveAttribute('aria-checked','true');
    await page.getByRole('radio').nth(1).click();
    let metrics=await(await page.request.get('http://harness-fixture:3099/metrics')).json();
    expect(metrics.generations).toBe(baseline.generations);
    expect(metrics.retained).toBe(1);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1)).toBe(false);
    await page.screenshot({path:'/qa/ultra-choice-mobile.png'});
    await page.setViewportSize({width:1440,height:1000});
    await page.screenshot({path:'/qa/ultra-choice-desktop.png'});
    await page.setViewportSize({width:390,height:844});
    await page.getByRole('radio').nth(1).click();
    await page.getByRole('button',{name:/^(Отправить|Submit)$/}).click();
    await expect(page.getByText('Ultra model-choice verification complete.',{exact:true})).toBeVisible({timeout:45000});
    metrics=await(await page.request.get('http://harness-fixture:3099/metrics')).json();
    expect(metrics.generations).toBe(baseline.generations+2);
    expect(metrics.models.slice(-2)).toEqual(['Krea2/krea2TurboFP8.safetensors','Krea2/krea2TurboFP8.safetensors']);
    expect(metrics.loras.slice(-2)).toEqual(Array.from({length:2},()=>[{name:'Krea2/studio-light.safetensors',strength:.65,clip_strength:0}]));
    const lifecycle=metrics.lifecycle.slice(baseline.lifecycle.length);
    expect(lifecycle.filter(event=>event==='image')).toHaveLength(2);
    for(let i=0;i<lifecycle.length;i++)if(lifecycle[i]==='image'){
      expect(lifecycle[i-1]).toBe('lease:end');expect(lifecycle[i+1]).toBe('lease:begin');
    }
    await expect.poll(async()=>(await(await page.request.get('http://harness-fixture:3099/metrics')).json()).retained).toBe(0);
    expect(errors).toEqual([]);
    await fs.writeFile('/qa/ultra-choice-report.json',JSON.stringify({ok:true,metrics,errors},null,2));
    console.log('Native Harness model picker passed: explicit waiting stage and timer, hidden question reopens, no image before confirmation, selected model used for both images, desktop/mobile verified.');
  }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
