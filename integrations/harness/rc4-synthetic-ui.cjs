const assert = require('node:assert/strict');
const { randomUUID } = require('node:crypto');
const { chromium, expect: playwrightExpect } = require(process.env.HARNESS_PLAYWRIGHT_TEST || '/opt/ai-gateway-ui-tests/node_modules/@playwright/test');
const { setTimeout: delay } = require('node:timers/promises');
async function until(check, timeout = 6500) {
  const end = Date.now() + timeout;
  for (;;) {
    try { await check(); return; }
    catch (error) { if (Date.now() >= end) throw error; }
    await delay(50);
  }
}
const expect = playwrightExpect ?? (element => ({
  toHaveAttribute: (name, value) => until(async () => assert.equal(await element.getAttribute(name, {timeout:300}), value)),
  toBeVisible: () => element.waitFor({state:'visible'}),
  toContainText: value => until(async () => assert((await element.textContent({timeout:300}))?.includes(value))),
  toHaveCount: (value, {timeout} = {}) => until(async () => assert.equal(await element.count(), value), timeout),
}));

const localTLS = process.env.HARNESS_BROWSER_ALPHA3_TLS === '1';
const base = localTLS ? 'https://ai.neurodock.ru/harness/' : 'http://gateway-fixture:3089/harness/';
const origin = new URL(base).origin;
const existingId = process.argv.slice(2).find(arg => !arg.startsWith('--'));
const id = existingId || 'ui-smoke-' + randomUUID();
assert.match(id,/^ui-smoke-[a-f0-9-]{36}$/);
const title = 'RC4 UI smoke ' + id.slice(-8);
const failures = [];
async function run(label, fn) {
  try { await fn(); console.log('PASS', label); return true; }
  catch (error) { console.log('FAIL',label,String(error).slice(0,950));failures.push(label);return false; }
}

(async()=>{
  const browser = await chromium.launch({headless:true, executablePath:process.env.HARNESS_CHROMIUM_BINARY,
    args:['--no-sandbox', ...(localTLS ? [
      '--host-resolver-rules=MAP ai.neurodock.ru:443 127.0.0.1:34489, MAP * ~NOTFOUND','--no-proxy-server',
    ] : process.env.HARNESS_BROWSER_LOOPBACK === '1' ? ['--host-resolver-rules=MAP gateway-fixture 127.0.0.1','--no-proxy-server'] : [])]});
  try {
    const mobileSettings=process.argv.includes('--mobile-settings'),touch=mobileSettings||process.argv.includes('--touch');
    const page = await browser.newPage({viewport:mobileSettings?{width:390,height:844}:{width:1440,height:900},isMobile:touch,hasTouch:touch,locale:'ru-RU',serviceWorkers:'block',ignoreHTTPSErrors:localTLS});
    const errors = [];
    const unavailable = new Set();
    const settingsDiagnostics = [];
    page.on('pageerror',e=>errors.push(e.message));
    page.on('console',message=>{
      const value=message.text();
      if(['error','warning'].includes(message.type()) && /settings|remote.?access|cordis|csp|inline script/i.test(value)) settingsDiagnostics.push(value.replace(/([?&]token=)[^\s&]+/g,'$1[redacted]').slice(0,320));
    });
    page.on('response',response=>{
      const {pathname}=new URL(response.url());
      if(response.status()>=400 && /^\/harness\//.test(pathname) && !pathname.includes(id)) unavailable.add(`${response.status()} ${pathname}`);
    });
    page.setDefaultTimeout(6500);
    await page.route('**/*',async route=>{
      const req=route.request(),url=new URL(req.url());
      if (url.origin!==origin) return route.abort();
      if (/\/api\/(?:session\/(?:prompt|interrupt|updateQueue)|workspace\/(?:archiveSession|unarchiveSession)|gateway-archive\/delete)$/.test(url.pathname)) {
        const data=req.postDataJSON();
        if (!JSON.stringify(data).includes(JSON.stringify(id))) {errors.push('Blocked action on a non-test session: '+url.pathname);return route.abort();}
      }
      return route.continue();
    });
    const loaded=await page.goto(base,{waitUntil:'domcontentloaded'});
    if(localTLS) assert.deepEqual(await loaded.serverAddr(),{ipAddress:'127.0.0.1',port:34489},'Only the isolated TLS fixture may receive test requests');
    await page.locator('body[data-gateway-harness]').waitFor({state:'attached',timeout:25000});
    const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});
    async function dismissWelcome() {
      try { await welcome.waitFor({state:'visible',timeout:1800}); }
      catch(error) { if(error.name==='TimeoutError')return; throw error; }
      await welcome.click();
    }
    await dismissWelcome();
    async function settings(mobile) {
      const more=page.getByRole('button',{name:'Меню аккаунта',exact:true});
      const direct=page.getByRole('button',{name:/^(Открыть настройки|Настройки|Settings|Open settings)$/}).and(page.locator('[aria-haspopup="dialog"]'));
      const menu=page.locator('button.gateway-harness-menu');
      if(mobile){
        await menu.waitFor();
        if(await menu.getAttribute('aria-expanded')!=='true'){
          if(touch)await menu.tap();else await menu.click();
        }
        await expect(menu).toHaveAttribute('aria-expanded','true');
      }
      if(await more.isVisible()){
        if(touch)await more.tap();else await more.click();
        if(localTLS)await expect(page.getByRole('menuitem',{name:'Вернуться в AI Gateway',exact:true})).toBeVisible();
        const item=page.getByRole('menuitem',{name:/^Настройки/});
        if(touch)await item.tap();else await item.click();
      }else if(await direct.isVisible()){
        if(touch)await direct.tap();else await direct.click();
      }else{
        console.log('Settings triggers:',await page.locator('button[aria-haspopup]:visible').evaluateAll(nodes=>nodes.map(el=>[el.getAttribute('aria-haspopup'),el.getAttribute('aria-label')])));
        const describe=await page.evaluate(async ({base,rpcId})=>{
          const response=await fetch(base+'api/settings/describe',{method:'POST',headers:{'Content-Type':'application/json'},
            body:JSON.stringify({type:'client-request',rpcId,method:'settings/describe',payload:{args:{}}})});
          const result=await response.json().catch(()=>null);
          return {status:response.status,ok:result?.result?.ok,error:result?.result?.error?.code,
            owner:globalThis.__DSH_REMOTE_ACCESS__?.owner, hasBaseline:!!globalThis.__DSH_REMOTE_ACCESS__};
        },{base,rpcId:randomUUID()});
        console.log('Fixture settings API status:',describe,'Unavailable paths:',[...unavailable], 'Console:',settingsDiagnostics.slice(-15));
        throw new Error('No visible settings trigger');
      }
      const dialog=page.getByRole('dialog',{name:'Настройки',exact:true});await dialog.waitFor();
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
      await dialog.getByRole('button',{name:'Закрыть',exact:true}).click();
    }
    if(mobileSettings){
      await page.locator('[data-composer-input]').waitFor();
      await settings(true);
      assert.deepEqual(errors,[]);
      console.log('PASS fresh 390x844 touch settings: drawer, account menu, dialog, no overflow, close');
      return;
    }
    async function rpc(method,fields) {
      const request={type:'client-request',rpcId:randomUUID(),method,payload:{args:{request:{sessionId:id,...fields}}}};
      const {status,result}=await page.evaluate(async ({url,request})=>{
        const response=await fetch(url,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(request)});
        return {status:response.status,result:response.ok?(await response.json()).result:null};
      },{url:base+'api/'+method,request});
      assert.equal(status,200,method);
      assert.ok(result?.ok,method+': '+JSON.stringify(result?.error));return result.value;
    }
    if(!existingId){
      await rpc('session/create',{cwd:'/workspace/deepseek-harness/default-workspace'});
      await rpc('session/rename',{title});
    }
    console.log('Independent synthetic session',id);
    if(!existingId)await rpc('session/prompt',{requestId:randomUUID(),mode:'queue',content:[{type:'text',text:title}]});
    const row=page.locator('[data-row-key="session:'+id+'"]');
    await page.reload({waitUntil:'domcontentloaded'});
    await page.locator('body[data-gateway-harness]').waitFor({state:'attached'});
    await dismissWelcome();
    await page.locator('[data-composer-input]').waitFor();
    const groups=page.locator('[data-row-key^="workspace:"][aria-expanded=false]');
    console.log('Closed groups:',await groups.count(),'JS errors:',errors);
    for(const group of await groups.all())if(await group.isVisible())await group.click();
    let selected=row;
    if(!await row.isVisible()){
      await page.getByRole('button',{name:'Поиск чатов',exact:true}).click();
      const search=page.locator('input:visible').last();await search.fill(title);
      selected=page.getByRole('treeitem').filter({hasText:title});
    }
    try { await selected.click(); }
    catch(error) {
      if(await selected.count())console.log('Selection blocking state:',await selected.first().evaluate(el=>({
        inert:el.closest('[inert]')?.className,
        dialogs:[...document.querySelectorAll('dialog[open], [aria-modal="true"]')].map(d=>({label:d.getAttribute('aria-label'),heading:d.querySelector('h1,h2')?.textContent?.trim().slice(0,100)})),
        control:document.activeElement?.getAttribute('aria-label'),
      })));
      throw error;
    }
    const composer=page.locator('[data-composer-input][contenteditable=true]');
    await composer.waitFor();
    await expect(row).toHaveAttribute('aria-selected','true');
    for(const width of [1440,390]) {
      await page.setViewportSize({width,height:width===390?844:900});
      const mobile=width===390;
      await run('settings '+width,()=>settings(mobile));
      if(mobile){
        const close=page.getByRole('button',{name:'Свернуть меню',exact:true});if(await close.isVisible())await close.click();
      }
      await run('files '+width,async()=>{
        const files=page.locator('[data-files-content]');
        if(!await files.isVisible()){
          const open=page.getByRole('button',{name:'Открыть правую панель',exact:true});
          if(await open.isVisible())await open.click();
          await page.locator('[data-sidebar-right-guide-entry="files"]').click();
        }
        await files.waitFor();
        assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
        const back=page.getByRole('button',{name:'К чату',exact:true});if(await back.isVisible())await back.click();
      });
    }
    await page.setViewportSize({width:1440,height:900});
    const marker=randomUUID().slice(-8),message='cancel-fixture '+title+' '+marker,queued='queued '+marker;
    await run('queue on active run and across viewport change',async()=>{
      if(touch)await page.setViewportSize({width:390,height:844});
      await composer.fill(message);
      await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
      await expect(page.getByText(message,{exact:true}).first()).toBeVisible();
      try { await page.getByText(/^Streaming(?: Streaming)*\s*$/).first().waitFor({timeout:10000}); }
      catch(error) {
        console.log('Fixture model state:',await page.locator('[role="alert"], [data-conversation-content]').allTextContents().then(rows=>rows.map(s=>s.trim().slice(-420)).filter(Boolean).slice(-5)));
        throw error;
      }
      await composer.fill(queued);
      const send=page.getByRole('button',{name:/^(Поставить сообщение в очередь|Добавить в очередь|Отправить сообщение в очередь|Queue message|Направить сообщение)$/});
      await send.click();
      const dock=page.locator('[data-queue-dock]');await expect(dock).toContainText(queued);
      await page.setViewportSize({width:390,height:844});
      await expect(dock).toBeVisible();await expect(dock).toContainText(queued);
      const box=await dock.boundingBox();assert.ok(box.x>=-1&&box.x+box.width<=391);
      await page.setViewportSize({width:1440,height:900});
      await expect(dock).toHaveCount(0,{timeout:65000});
    });
    await page.setViewportSize({width:1440,height:900});
    await run('archive own chat using native menu',async()=>{
      await row.click({button:'right'});
      await page.getByRole('menuitem',{name:/^(Архивировать|В архив|Переместить в архив|Archive)( чат)?$/i}).click();
      const confirm=page.getByRole('button',{name:'Остановить и в архив',exact:true});
      const filter=page.getByText('открыть архив',{exact:true});
      await confirm.or(filter).first().waitFor();
      if(await confirm.isVisible()){
        console.log('Observed running-chat archive confirmation');
        await confirm.click();
      }
      await filter.click();
      await expect(row).toHaveAttribute('aria-description','Сначала верните чат из архива.');
      await row.click({button:'right'});
      await expect(page.getByRole('menuitem',{name:'Вернуть из архива',exact:true})).toBeVisible();
      const remove=page.getByRole('menuitem',{name:'Удалить навсегда',exact:true});
      await expect(remove).toBeVisible();
      const dialog=page.waitForEvent('dialog').then(async d=>{const message=d.message();await d.dismiss();assert.equal(d.type(),'confirm');assert.ok(message.includes(title));});
      await Promise.all([dialog,remove.click()]);
      await expect(row).toHaveAttribute('aria-description','Сначала верните чат из архива.');
      console.log('Archive persisted; permanent-delete confirmation dismissed without deletion');
    });
    if(failures.length) console.log('Visible UI controls:',await page.locator('button[aria-label]:visible').evaluateAll(els=>els.map(e=>e.getAttribute('aria-label')).filter(s=>!/[0-9]/.test(s)).slice(0,35)));
    await run('no uncaught page errors or cross-session actions',async()=>assert.deepEqual(errors,[]));
  } finally { await browser.close(); }
  if(failures.length)process.exitCode=1;
})().catch(e=>{console.error(String(e).slice(0,1000));process.exitCode=1;});
