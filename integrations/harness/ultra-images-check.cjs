const {chromium,expect}=require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');
const fs=require('node:fs/promises');
const {createHash}=require('node:crypto');

(async()=>{
  const browser=await chromium.launch({headless:true,args:['--no-sandbox']}),errors=[],report={viewports:[]};
  const page=await browser.newPage({viewport:{width:390,height:844},hasTouch:true,locale:'ru-RU'});
  page.on('pageerror',error=>errors.push(error.message));
  try{
    await page.goto('http://gateway-fixture:3089/harness/');
    const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});
    await expect(welcome).toBeVisible({timeout:20000});await welcome.click();await expect(welcome).not.toBeVisible();
    await page.locator('input[type=file]').setInputFiles({name:'image-delivery-fixture.txt',mimeType:'text/plain',buffer:Buffer.from('Synthetic image delivery verification.')});
    await expect(page.locator('[data-composer-input]')).toHaveAttribute('contenteditable','true');
    await page.locator('[data-composer-input]').fill('image-delivery-fixture: generate one green ceramic vase image.');
    await page.getByRole('button',{name:/^(Отправить сообщение|Send message)$/}).click();
    await expect(page.getByRole('radio')).toHaveCount(1,{timeout:45000});
    await page.getByRole('radio').first().click();await page.getByRole('button',{name:/^(Отправить|Submit)$/}).click();
    const figure=page.locator('[data-gateway-generated-image]:visible').first(),image=figure.locator('img').first();
    await expect(figure).toBeVisible({timeout:45000});
    await expect.poll(()=>image.evaluate(element=>element.complete&&element.naturalWidth>0)).toBe(true);
    await expect(page.getByText('Image delivery verification complete.',{exact:true})).not.toBeVisible();
    report.visibleBeforeFinalReply=true;
    const original=await page.request.get(await image.getAttribute('src'));expect(original.status()).toBe(200);
    expect(original.headers()['content-type']).toBe('image/png');const originalBytes=await original.body();
    report.sha256=createHash('sha256').update(originalBytes).digest('hex');
    await expect(page.getByText('Image delivery verification complete.',{exact:true})).toBeVisible({timeout:20000});
    for(const width of [360,390,430,1440]){
      await page.setViewportSize({width,height:width===1440?1000:844});await figure.scrollIntoViewIfNeeded();
      const bounds=await figure.boundingBox(),picture=await image.boundingBox();
      expect(bounds.x).toBeGreaterThanOrEqual(0);expect(bounds.x+bounds.width).toBeLessThanOrEqual(width+1);
      expect(picture.width).toBeGreaterThan(width===1440?400:width*.7);
      expect(picture.height).toBeGreaterThan(250);
      const caption=await figure.locator('figcaption').boundingBox(),composer=await page.locator('[data-composer-input]').boundingBox();
      expect(caption.y+caption.height).toBeLessThanOrEqual(composer.y);
      expect(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1)).toBe(false);
      await page.screenshot({path:`/qa/ultra-image-chat-${width}.png`});
      await figure.getByRole('button',{name:'Открыть изображение'}).first().click();
      const viewer=page.locator('[data-gateway-image-viewer]');await expect(viewer).toBeVisible();
      if(width<720){const close=await viewer.getByRole('button',{name:'Закрыть',exact:true}).boundingBox();expect(close.y).toBeLessThan(30);expect(close.x+close.width).toBeGreaterThan(width-25);}
      const buttons=await viewer.locator('button,a').evaluateAll(elements=>elements.map(element=>({width:element.getBoundingClientRect().width,height:element.getBoundingClientRect().height})));
      for(const button of buttons){expect(button.width).toBeGreaterThanOrEqual(44);expect(button.height).toBeGreaterThanOrEqual(44);}
      await viewer.getByRole('button',{name:'Увеличить',exact:true}).click();await expect(viewer.locator('[data-gateway-image-zoom]')).toHaveText('150%');
      await viewer.getByRole('button',{name:'Вписать изображение',exact:true}).click();await expect(viewer.locator('[data-gateway-image-zoom]')).toHaveText('100%');
      if(width===390){
        const cdp=await page.context().newCDPSession(page),box=await viewer.locator('[data-gateway-image-stage]').boundingBox(),x=box.x+box.width/2,y=box.y+box.height/2;
        await cdp.send('Input.dispatchTouchEvent',{type:'touchStart',touchPoints:[{x:x-30,y,id:1},{x:x+30,y,id:2}]});
        await cdp.send('Input.dispatchTouchEvent',{type:'touchMove',touchPoints:[{x:x-75,y,id:1},{x:x+75,y,id:2}]});
        await cdp.send('Input.dispatchTouchEvent',{type:'touchEnd',touchPoints:[]});
        await expect.poll(()=>viewer.locator('[data-gateway-image-zoom]').textContent()).not.toBe('100%');
        expect(await page.evaluate(()=>visualViewport.scale)).toBe(1);report.pinchZoom=true;await cdp.detach();
      }
      if(width===1440){await viewer.locator('[data-gateway-image-stage]').hover();await page.mouse.wheel(0,-300);await expect.poll(()=>viewer.locator('[data-gateway-image-zoom]').textContent()).not.toBe('100%');report.wheelZoom=true;}
      await page.screenshot({path:`/qa/ultra-image-viewer-${width}.png`});
      await viewer.getByRole('button',{name:'Закрыть',exact:true}).click();await expect(viewer).not.toBeVisible();
      report.viewports.push({width,bounds,picture});
    }
    await page.reload();await expect(page.locator('[data-gateway-generated-image]:visible')).toHaveCount(1,{timeout:20000});
    await expect.poll(()=>page.locator('[data-gateway-generated-image]:visible img').evaluate(element=>element.complete&&element.naturalWidth>0)).toBe(true);
    report.survivesReload=true;
    const downloadPromise=page.waitForEvent('download');await page.locator('[data-gateway-generated-image]:visible').getByRole('link',{name:'Скачать оригинал'}).click();
    const download=await downloadPromise,bytes=await fs.readFile(await download.path());
    expect(createHash('sha256').update(bytes).digest('hex')).toBe(report.sha256);report.originalDownload=true;
    const metrics=await(await page.request.get('http://harness-fixture:3099/metrics')).json();expect(metrics.generations).toBe(1);
    expect(metrics.lifecycle.filter(event=>event==='model')).toHaveLength(3);report.metrics=metrics;
    expect(errors).toEqual([]);report.ok=true;
    await fs.writeFile('/qa/ultra-images-report.json',JSON.stringify({...report,errors},null,2));
    console.log('Image delivery passed: automatic large preview before final model reply, durable workspace PNG, reload, original download, mobile pinch and desktop zoom.');
  }catch(error){await page.screenshot({path:'/qa/ultra-images-failure.png'}).catch(()=>{});await fs.writeFile('/qa/ultra-images-failure.txt',String(error)+'\n'+JSON.stringify(errors));throw error;}
  finally{await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
