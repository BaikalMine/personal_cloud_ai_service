const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
(async () => {
  const browser = await chromium.launch({ headless:true, args:['--no-sandbox'] });
  try {
    const page = await browser.newPage({ viewport:{ width:390,height:844 }, isMobile:true,hasTouch:true,locale:'ru-RU',colorScheme:'dark' });
    const errors=[]; page.on('pageerror', error => errors.push(error.message));
    await page.goto('http://gateway-fixture:3089/harness/');
    await page.locator('body[data-gateway-harness]').waitFor();
    const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});
    await page.waitForTimeout(1200); if(await welcome.isVisible()) await welcome.click();
    const menu=page.getByRole('button',{name:/^(Открыть меню|Меню|Открыть боковую панель)$/});
    if(await menu.isVisible()) await menu.click();
    console.log('Navigation:', (await page.locator('body').innerText()).slice(0,1200));
    await page.screenshot({path:'/qa/mnemon-russian-navigation.png'});
    const memory=page.getByText('Память',{exact:true}).first();
    await memory.click();
    await page.waitForTimeout(1500);
    await page.screenshot({path:'/qa/mnemon-russian-mobile.png'});
    const body=await page.locator('body').innerText();
    console.log('Visible synthetic test UI:',body.slice(0,2500));
    assert(!/[\u3400-\u9fff]/u.test(body),'Chinese text remains in the visible memory UI');
    for(const label of ['Оперативная память','Документы проекта']) {
      await page.getByText(label,{exact:true}).nth(1).click();
      await page.waitForTimeout(400);
      const current=await page.locator('body').innerText();
      console.log(label + ':', current.slice(0,3500));
      assert(!/[\u3400-\u9fff]/u.test(current),`Chinese text remains on ${label}`);
      await page.screenshot({path:label === 'Оперативная память' ? '/qa/mnemon-runtime-ru.png' : '/qa/mnemon-documents-ru.png'});
      const action=label === 'Оперативная память' ? 'Добавить запись' : 'Новый документ';
      await page.getByRole('button',{name:action,exact:true}).click();
      await page.waitForTimeout(250);
      assert(!/[\u3400-\u9fff]/u.test(await page.locator('body').innerText()),`Chinese text remains in ${action} form`);
      await page.keyboard.press('Escape');
    }
    assert.deepEqual(errors,[]);
  } finally { await browser.close(); }
})().catch(error=>{console.error(error);process.exitCode=1});
