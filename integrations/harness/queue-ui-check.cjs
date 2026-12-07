const {chromium,expect}=require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');
(async()=>{
 const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
 try {
 const desktop=process.env.QUEUE_DESKTOP==='1';
 const page=await browser.newPage({viewport:desktop?{width:1440,height:1000}:{width:390,height:844},isMobile:!desktop,hasTouch:!desktop,locale:'ru-RU'});
 page.on('pageerror',e=>console.log('PAGE ERROR',e.message));
 await page.goto('http://gateway-fixture:3089/harness/');await page.locator('body[data-gateway-harness]').waitFor();
 await page.waitForTimeout(2000);
 const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});if(await welcome.isVisible())await welcome.click();
 await page.locator('input[type=file]').first().setInputFiles({name:'fixture.txt',mimeType:'text/plain',buffer:Buffer.from('Synthetic.')});
 await page.waitForTimeout(3000);
 console.log('INITIAL',await page.locator('body').innerText());
 await page.screenshot({path:'/qa/queue-initial.png'});
 const input=page.locator('[data-composer-input]');await input.fill('queue-start');
 await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
 await expect(page.getByText('Synthetic running.',{exact:false}).first()).toBeVisible({timeout:30000});
 await input.fill('queue-correction');
 console.log('BUTTONS',await page.getByRole('button').evaluateAll(els=>els.map(e=>({label:e.getAttribute('aria-label'),text:e.innerText})).filter(e=>e.label||e.text)));
 const send=page.getByRole('button',{name:/^(Поставить сообщение в очередь|Добавить в очередь|Отправить сообщение в очередь|Queue message|Направить сообщение)$/});
 console.log('SEND COUNT',await send.count());
 if(await send.count()) await send.first().click();
 else { await page.screenshot({path:'/qa/queue-before.png'}); throw new Error('No queue button found'); }
 await page.waitForTimeout(1500);
 console.log('AFTER',await page.locator('body').innerText());
 await page.screenshot({path:'/qa/queue-after.png'});
 await expect(page.locator('[data-queue-dock]')).toContainText('queue-correction');
 await page.getByRole('button',{name:'Передать сообщение в текущую задачу',exact:true}).or(page.getByRole('button',{name:'Направить сообщение из очереди',exact:true})).click();
 await page.waitForTimeout(500);
 await expect(page.locator('[data-queue-dock]')).toContainText('Корректировка ожидает обработки');
 await page.reload(); await page.locator('body[data-gateway-harness]').waitFor();
 await expect(page.locator('[data-queue-dock]')).toContainText('queue-correction');
 await expect(page.locator('[data-queue-dock]')).toContainText('Корректировка ожидает обработки');
 await page.screenshot({path:'/qa/queue-correction-pending.png'});
 const bounds=await page.locator('[data-queue-dock]').boundingBox();
 const card=await page.locator('[data-composer-card]').boundingBox();
 expect(bounds.y+bounds.height).toBeLessThanOrEqual(card.y+2);
 await expect(page.getByText('Synthetic done.',{exact:false}).last()).toBeVisible({timeout:80000});
 await expect(page.locator('[data-queue-dock]')).toHaveCount(0,{timeout:20000});
 await page.route('**/api/session/prompt', route => route.fulfill({json:{type:'client-response',rpcId:route.request().postDataJSON().rpcId,result:{ok:false,error:{code:'session/agent-busy',message:'Synthetic admission failure',details:{reason:'fixture'}}}}}));
 await input.fill('keep-rejected-draft');
 await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
 await expect(input).toHaveText('keep-rejected-draft');
 await expect(page.getByRole('button',{name:'Отправить сообщение',exact:true})).toBeEnabled();
 console.log(JSON.stringify({desktop,queue:true,steering:true,reload:true,drained:true,rejectedDraftRetained:true}));
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1});
