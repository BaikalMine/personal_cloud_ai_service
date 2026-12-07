const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');

(async () => {
  const browser = await chromium.launch({headless:true,args:['--no-sandbox']});
  const failures=[];
  try {
    for(const width of [320,390,1440]) {
      const mobile=width<700, errors=[];
      const context=await browser.newContext({viewport:{width,height:mobile?844:900},isMobile:mobile,hasTouch:mobile,locale:'ru-RU'});
      const page=await context.newPage();
      page.on('pageerror',e=>errors.push(e.message));
      page.on('console',m=>{if(m.type()==='error'&&!m.text().startsWith('Failed to load resource:')) errors.push(m.text());});
      try {
        await page.goto('http://gateway-fixture:3089/harness/');
        await page.locator('body[data-gateway-harness]').waitFor({timeout:30000});
        const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});if(await welcome.isVisible()) await welcome.click();
        const composer=page.locator('[data-composer-input][contenteditable="true"]');await composer.waitFor({timeout:30000});
        const synthetic='Synthetic selection check '+width+' '.repeat(2)+'neutral fixture text. '.repeat(100);
        await composer.fill(synthetic);
        await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
        await page.getByText('Fixture ready.',{exact:true}).first().waitFor({timeout:30000});
        const chat=await page.evaluate(async width=>{
          const scroll=document.querySelector('[data-conversation-scroll]');
          const walker=document.createTreeWalker(document.querySelector('[data-conversation-content]'),NodeFilter.SHOW_TEXT);let node;
          while(walker.nextNode()) if(walker.currentNode.textContent.includes('Synthetic selection check '+width)){node=walker.currentNode;break;}
          if(!scroll||!node) throw new Error('synthetic chat text or scroller not found');
          const range=document.createRange();range.setStart(node,0);range.setEnd(node,Math.min(node.length,50));
          const selection=getSelection();selection.removeAllRanges();selection.addRange(range);const before=selection.toString();
          scroll.scrollTop=0;await new Promise(r=>setTimeout(r,200));scroll.scrollTop=scroll.scrollHeight;await new Promise(r=>setTimeout(r,200));
          return {length:before.length,unchanged:before===selection.toString()};
        },width);
        assert(chat.length>0&&chat.unchanged,'chat selection changed after scroll');
        console.log(`PASS chat selection width=${width}`);
        await page.getByRole('button',{name:'Открыть правую панель',exact:true}).click();
        await page.locator('[data-sidebar-right-guide-entry="files"]').click();
        await page.locator('[data-files-content]').waitFor({state:'visible'});
        const filename=`qa-022-selection-${width}-${Date.now()}.md`;
        const text='# Synthetic fixture\n\n'+('Neutral sample paragraph with words for wrapping and selection. '.repeat(20)+'\n\n').repeat(80);
        await page.locator('input[type=file][aria-label="Загрузить файлы"]').setInputFiles({name:filename,mimeType:'text/markdown',buffer:Buffer.from(text)});
        await page.getByText(filename,{exact:true}).waitFor({timeout:30000});
        await page.getByText(filename,{exact:true}).click();
        const preview=page.locator('[data-textpreview-state="text"]');await preview.waitFor({timeout:30000});
        const result=await page.evaluate(async()=>{
          const scroll=document.querySelector('[data-textpreview-body]');
          const root=document.querySelector('[data-document-markdown]')||scroll;
          if(!scroll||!root) throw new Error('synthetic preview not found');
          const walker=document.createTreeWalker(root,NodeFilter.SHOW_TEXT);let node;
          while(walker.nextNode())if(walker.currentNode.textContent.includes('Neutral sample paragraph')){node=walker.currentNode;break;}
          if(!node)throw new Error('synthetic document text not found');
          const range=document.createRange();range.setStart(node,0);range.setEnd(node,30);const sel=getSelection();sel.removeAllRanges();sel.addRange(range);const before=sel.toString();
          const paragraph=document.createRange();paragraph.selectNodeContents(node);
          const lines=new Set([...paragraph.getClientRects()].map(rect=>Math.round(rect.top))).size;
          const layout={client:scroll.clientWidth,scroll:scroll.scrollWidth,lines};
          scroll.scrollTop=scroll.scrollHeight;await new Promise(r=>setTimeout(r,200));scroll.scrollTop=0;await new Promise(r=>setTimeout(r,200));
          return {length:before.length,unchanged:before===sel.toString(),...layout};
        });
        assert(result.length>0&&result.unchanged,'document selection changed after scroll');
        assert(result.scroll<=result.client+1,`document horizontal overflow: ${JSON.stringify(result)}`);
        assert(result.lines>1,`synthetic paragraph did not wrap: ${JSON.stringify(result)}`);
        assert.deepEqual(errors,[],'JavaScript errors');
        console.log(`PASS document selection/wrap width=${width}`);
      } catch(error) {failures.push({width,error:String(error),errors});console.error('FAIL',width,String(error));}
      finally {await context.close();}
    }
  } finally {await browser.close();}
  if(failures.length){console.error(JSON.stringify(failures,null,2));process.exitCode=1;}
})().catch(error=>{console.error(error);process.exitCode=1;});
