const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const fs = require('node:fs/promises');
(async () => {
  const browser = await chromium.launch({headless:true,args:['--no-sandbox']});
  const page = await browser.newPage({viewport:{width:390,height:844}});
  await page.goto('http://gateway-fixture:3089/harness/');
  await page.waitForTimeout(3500);
  const notice = page.getByRole('button',{name:/^(Continue|Продолжить)$/});
  if(await notice.isVisible()) await notice.click();
  const tree = await page.evaluate(() => {
    function describe(el) {
      return [el,...Array.from((function*(){let p=el.parentElement;while(p&&p!==document.body){yield p;p=p.parentElement}})())].map(n=>({tag:n.tagName,class:n.className,attrs:Array.from(n.attributes).filter(a=>a.name.startsWith('data-')).map(a=>[a.name,a.value])}));
    }
    return {input:describe(document.querySelector('[data-composer-input]')),buttons:Array.from(document.querySelectorAll('button')).map(el=>({label:el.getAttribute('aria-label')||el.title||el.textContent.trim(),tree:describe(el).slice(0,5)}))};
  });
  await fs.writeFile('/qa/baseline-dom.json',JSON.stringify(tree,null,2));
  await page.screenshot({path:'/qa/baseline-chat.png'});
  const menu = page.getByRole('button',{name:/^(Open menu|Открыть меню)$/});
  if(await menu.isVisible()) await menu.click();
  await page.getByRole('button',{name:/^(Settings|Настройки)$/}).click();
  await page.waitForTimeout(500);
  await page.screenshot({path:'/qa/baseline-settings.png'});
  console.log(await page.getByRole('dialog').evaluate(el=>({rect:el.getBoundingClientRect().toJSON(),html:el.outerHTML.slice(0,7000)})));
  await browser.close();
})().catch(e=>{console.error(e);process.exit(1)});
