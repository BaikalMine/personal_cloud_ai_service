const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
(async () => {
  const browser = await chromium.launch({headless:true,args:['--no-sandbox']});
  const page = await browser.newPage({viewport:{width:390,height:844},isMobile:true,hasTouch:true,locale:'ru-RU'});
  try {
    await page.goto('http://gateway-fixture:3089/harness/');
    await page.locator('body[data-gateway-harness]').waitFor();
    await page.waitForTimeout(1200);
    const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/}); if(await welcome.isVisible()) await welcome.click();
    await page.locator('input[type=file]').first().setInputFiles({name:'selection-fixture.txt',mimeType:'text/plain',buffer:Buffer.from('Synthetic test attachment.')});
    const composer=page.locator('[data-composer-input]');
    await composer.fill('Synthetic selection example. '.repeat(120));
    await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
    await page.getByText('Neutral verification complete.',{exact:true}).waitFor({timeout:30000});
    const chat = await page.evaluate(async () => {
      const scroll=document.querySelector('[data-conversation-scroll]');
      const text=[...document.querySelectorAll('[data-conversation-content] *')].flatMap(e=>[...e.childNodes]).find(n=>n.nodeType===3&&n.textContent.includes('Synthetic selection example.'));
      if(!scroll||!text) throw Error('synthetic chat not found');
      const range=document.createRange();range.setStart(text,0);range.setEnd(text,Math.min(text.length,100));
      const sel=getSelection();sel.removeAllRanges();sel.addRange(range);const before=sel.toString();
      scroll.scrollTop=0;await new Promise(r=>setTimeout(r,250));scroll.scrollTop=scroll.scrollHeight;await new Promise(r=>setTimeout(r,250));
      return {before:before.length,after:sel.toString().length,unchanged:before===sel.toString(),tabs:getComputedStyle(document.querySelector('[data-conversation-tabs]')).userSelect};
    });
    assert(chat.unchanged,'chat selection changed on programmatic scroll');
    await page.getByRole('button',{name:'Открыть правую панель',exact:true}).click();
    await page.locator('[data-sidebar-right-guide-entry="files"]').click();
    await page.getByText('Тестовый рассказ.md',{exact:true}).click();
    await page.locator('[data-textpreview-state="text"]').waitFor();
    const file=await page.evaluate(async()=>{
      const scroll=document.querySelector('[data-textpreview-body]');
      const root=document.querySelector('[data-document-markdown]') || scroll;
      const walker=document.createTreeWalker(root,NodeFilter.SHOW_TEXT);let text;while(walker.nextNode()){if(walker.currentNode.length>20){text=walker.currentNode;break;}}
      if(!scroll||!text) throw Error('synthetic document not found');
      const range=document.createRange();range.setStart(text,0);range.setEnd(text,20);const sel=getSelection();sel.removeAllRanges();sel.addRange(range);const before=sel.toString();
      scroll.scrollTop=scroll.scrollHeight;await new Promise(r=>setTimeout(r,250));scroll.scrollTop=0;await new Promise(r=>setTimeout(r,250));
      return {before:before.length,after:sel.toString().length,unchanged:before===sel.toString()};
    });
    assert(file.unchanged,'file selection changed on programmatic scroll');
    console.log(JSON.stringify({chat,file,method:'programmatic selection and scroll; Android native handles not simulated'}));
  } finally { await browser.close(); }
})().catch(e=>{console.error(e);process.exitCode=1});
