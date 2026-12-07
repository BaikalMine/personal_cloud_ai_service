const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');

(async () => {
  const browser = await chromium.launch({headless:true,args:['--no-sandbox']});
  const failures = [];
  try {
    for (const width of [320,390,1440]) {
      const mobile = width < 700;
      const context = await browser.newContext({viewport:{width,height:mobile?844:900},isMobile:mobile,hasTouch:mobile,locale:'ru-RU'});
      const page = await context.newPage(), errors = [];
      page.on('pageerror', error => errors.push(error.stack || error.message));
      page.on('console', message => { if (message.type() === 'error' && !message.text().startsWith('Failed to load resource:')) errors.push(`console: ${message.text()}`); });
      page.on('response', response => { if (response.status() === 403) console.log('HTTP403', new URL(response.url()).pathname); });
      try {
        await page.goto('http://gateway-fixture:3089/harness/', {waitUntil:'domcontentloaded'});
        await page.locator('body[data-gateway-harness]').waitFor({timeout:30000});
        const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});
        if (await welcome.isVisible()) await welcome.click();
        await page.locator('[data-composer-input][contenteditable="true"]').waitFor({timeout:20000});
        if (mobile) await page.locator('button.gateway-harness-menu').click();
        await page.getByRole('button',{name:'Меню аккаунта',exact:true}).click();
        const settings=page.getByText('Настройки',{exact:true});
        await settings.waitFor({state:'visible',timeout:10000});
        await settings.click();
        const dialog=page.getByRole('dialog',{name:'Настройки',exact:true});
        await dialog.waitFor({state:'visible',timeout:10000});
        const dimensions=await page.evaluate(()=>({width:innerWidth,scroll:document.documentElement.scrollWidth}));
        assert(dimensions.scroll<=width+1,`horizontal overflow: ${JSON.stringify(dimensions)}`);
        console.log(`PASS settings width=${width}`);
        const close=dialog.getByRole('button',{name:'Закрыть',exact:true});
        await close.click();
        if (mobile) {
          const dismiss=page.getByRole('button',{name:'Свернуть меню',exact:true});
          if (await dismiss.isVisible()) await dismiss.click();
        }
        await page.getByRole('button',{name:'Открыть правую панель',exact:true}).click();
        const guide=page.locator('[data-sidebar-right-guide-entry="files"]');
        await guide.click();
        await page.locator('[data-files-content]').waitFor({state:'visible',timeout:15000});
        console.log(`PASS sidebar/files width=${width}`);
        await page.waitForTimeout(500);
        assert.deepEqual(errors,[],`JS errors width=${width}`);
      } catch(error) {
        console.log('VISIBLE_BUTTONS', width, JSON.stringify(await page.locator('button').evaluateAll(nodes => nodes.map(e=>({name:e.getAttribute('aria-label')||e.title||e.innerText,box:(()=>{const b=e.getBoundingClientRect();return {x:b.x,y:b.y,w:b.width,h:b.height};})()})).filter(v=>v.box.w&&v.box.h).slice(0,60))));
        failures.push({width,error:String(error),errors});
        console.error(`FAIL width=${width}`, String(error));
      } finally { await context.close(); }
    }
  } finally { await browser.close(); }
  if (failures.length) { console.error(JSON.stringify(failures,null,2)); process.exitCode=1; }
})().catch(error=>{console.error(error);process.exitCode=1});
