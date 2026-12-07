const { chromium } = require('/opt/ai-gateway-ui-tests/node_modules/playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');

(async () => {
  const browser = await chromium.launch({ headless:true, args:['--no-sandbox'] });
  const context = await browser.newContext({ viewport:{width:390,height:844}, isMobile:true, hasTouch:true, locale:'ru-RU' });
  const page = await context.newPage(), errors = [], report = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.goto('http://gateway-fixture:3089/harness/');
  await page.locator('body[data-gateway-harness]').waitFor();
  await page.waitForTimeout(1500);
  const welcome = page.getByRole('button', {name:/^(Продолжить|Continue)$/});
  if (await welcome.isVisible()) await welcome.click();
  await page.waitForTimeout(300);
  await page.locator('input[type=file]').first().setInputFiles({name:'files-ui-fixture.txt',mimeType:'text/plain',buffer:Buffer.from('Synthetic file panel verification.')});
  await page.getByRole('button',{name:'Удалить файл files-ui-fixture.txt',exact:true}).waitFor();
  await page.waitForTimeout(600);
  if (await welcome.isVisible()) await welcome.click();
  console.log('Initial modal:',await page.locator('[role=dialog]').allTextContents());
  await page.getByRole('button',{name:'Открыть правую панель',exact:true}).click();
  await page.locator('[data-sidebar-right-guide-entry="files"]').click();
  await page.locator('[data-files-state="tree"]').waitFor();
  await page.waitForTimeout(700);
  console.log('Workspace tree:',await page.locator('[data-files-state="tree"]').innerText());
  await fs.writeFile('/qa/files-tree-debug.html',await page.locator('[data-sidebar-right-open]').innerHTML());
  const filename='Последняя луна - очень длинное название главы и заметок.md';
  await page.getByText(filename,{exact:true}).click();
  await page.locator('[data-textpreview-state="text"]').waitFor();
  await page.emulateMedia({colorScheme:'dark'});
  await page.waitForTimeout(500);
  const panel=page.locator('[data-sidebar-right-open]');
  const dom=await panel.evaluate(el=>({html:el.outerHTML.slice(0,20000),buttons:[...el.querySelectorAll('button')].map(b=>({label:b.getAttribute('aria-label')||b.title||b.textContent,attrs:[...b.attributes].filter(x=>x.name.startsWith('data-')).map(x=>[x.name,x.value]),rect:b.getBoundingClientRect().toJSON()}))}));
  await fs.writeFile('/qa/files-panel-dom.json',JSON.stringify(dom,null,2));
  await page.screenshot({path:'/qa/files-mobile-baseline.png'});
  if(process.env.HARNESS_FILES_BASELINE==='1'){console.log('File panel baseline captured');await browser.close();return;}
  async function geometry(name){
    const result=await panel.evaluate(el=>({width:innerWidth,scroll:document.documentElement.scrollWidth,panel:el.getBoundingClientRect().toJSON(),header:el.querySelector('.dhJKeW_header')?.getBoundingClientRect().toJSON(),buttons:[...el.querySelectorAll('button')].filter(b=>b.getBoundingClientRect().width&&getComputedStyle(b).visibility!=='hidden'&&!b.closest('[hidden]')).map(b=>({label:b.getAttribute('aria-label'),...b.getBoundingClientRect().toJSON()}))}));
    assert(result.scroll<=result.width+1,name+' page overflow');
    assert(result.panel.x>=-1&&result.panel.right<=result.width+1,name+' panel overflow');
    report.push({name,...result});
  }
  for(const width of [360,390,430]){await page.setViewportSize({width,height:844});await page.waitForTimeout(250);await geometry('preview-'+width);await page.screenshot({path:'/qa/files-preview-'+width+'.png'});}
  await page.setViewportSize({width:390,height:844});
  async function files(){
    const back=page.getByRole('button',{name:'К файлам',exact:true});
    if(await back.isVisible()) await back.click();
    else await page.locator('[data-dockkit-tab]:has(.k-1LKG_titleIcon)').first().click();
    await page.locator('[data-files-state="tree"]').waitFor();
  }
  async function action(name,command){
    await page.getByRole('button',{name:'Действия: '+name,exact:true}).click();
    await page.getByRole('menuitem',{name:command,exact:true}).click();
    try { await page.locator('dialog[data-gateway-file-dialog]').waitFor({timeout:5000}); }
    catch(error){ console.log('Client errors:',errors);console.log('Dialogs:',await page.locator('dialog').allTextContents());await page.screenshot({path:'/qa/files-action-failure.png'});throw error; }
    await page.getByRole('dialog').getByText('Загрузка...',{exact:true}).waitFor({state:'hidden'});
    const alert=page.getByRole('dialog').getByRole('alert');
    if(await alert.count()) throw new Error('File API: '+await alert.innerText());
  }
  await files();
  await geometry('file-list');
  const rowActions=await page.locator('[data-files-entry]').evaluateAll(rows=>rows.map(row=>({row:row.querySelector('.k-1LKG_row').getBoundingClientRect().toJSON(),action:row.querySelector('[data-gateway-file-actions]').getBoundingClientRect().toJSON()})));
  for(const item of rowActions){assert(item.action.x>=item.row.right-60,'File menu must align to the right of its row');assert(Math.abs(item.action.y-item.row.y)<=4,'File menu must not fall below its row');}
  await page.screenshot({path:'/qa/files-list-mobile.png'});
  await action('delete-me.txt','Удалить');
  await page.getByRole('dialog').getByRole('button',{name:'Отмена',exact:true}).click();
  assert(await page.getByText('delete-me.txt',{exact:true}).isVisible());
  await page.getByText('delete-me.txt',{exact:true}).click();
  await action('delete-me.txt','Удалить');
  await page.getByRole('dialog').getByRole('button',{name:'Удалить',exact:true}).click();
  await page.locator('dialog[data-gateway-file-dialog]').waitFor({state:'hidden'});
  await page.getByText('delete-me.txt',{exact:true}).waitFor({state:'hidden'});
  await files();
  await page.getByText('rename-me.txt',{exact:true}).click();
  await action('rename-me.txt','Переименовать');
  await page.getByRole('dialog').locator('input').fill('Переименованный файл.txt');
  await page.getByRole('dialog').getByRole('button',{name:'Переименовать',exact:true}).click();
  await page.locator('dialog[data-gateway-file-dialog]').waitFor({state:'hidden'});
  await page.locator('[data-textpreview-path]').filter({hasText:'Переименованный файл.txt'}).waitFor();
  await files();
  await page.locator('[data-files-state="tree"]').getByText('Переименованный файл.txt',{exact:true}).waitFor();
  await action('edit-me.md','Редактировать текст');
  await page.getByRole('dialog').locator('textarea').fill('# After\n\nПроверено на телефоне.');
  await page.screenshot({path:'/qa/files-editor-mobile.png'});
  await page.getByRole('dialog').getByRole('button',{name:'Сохранить',exact:true}).click();
  await page.locator('dialog[data-gateway-file-dialog]').waitFor({state:'hidden'});
  await page.getByText('edit-me.md',{exact:true}).click();
  await page.getByText('Проверено на телефоне.',{exact:true}).waitFor();
  await action('edit-me.md','Редактировать текст');
  await page.getByRole('dialog').locator('textarea').fill('Unsaved draft');
  await page.getByRole('dialog').getByRole('button',{name:'Закрыть',exact:true}).click();
  await page.getByRole('dialog').getByRole('button',{name:'Продолжить редактирование',exact:true}).click();
  assert.equal(await page.getByRole('dialog').locator('textarea').inputValue(),'Unsaved draft');
  await page.getByRole('dialog').getByRole('button',{name:'Закрыть',exact:true}).click();
  await page.getByRole('dialog').getByRole('button',{name:'Отбросить изменения',exact:true}).click();
  await page.locator('dialog[data-gateway-file-dialog]').waitFor({state:'hidden'});
  const guard=await page.evaluate(async()=>{
    const sessionId=document.querySelector('[data-sidebar-right-session]').getAttribute('data-sidebar-right-session');
    const response=await fetch(new URL('./api/gateway-files/manage',document.baseURI),{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action:'inspect',sessionId,path:'/etc/passwd'})});
    return response.json();
  });
  assert.equal(guard.error.code,'outside_workspace');
  await files();
  await action('notes','Удалить');
  await page.getByRole('dialog').getByRole('button',{name:'Удалить',exact:true}).click();
  await page.getByRole('dialog').getByRole('alert').filter({hasText:'Папка не пустая'}).waitFor();
  await page.getByRole('dialog').getByRole('button',{name:'Отмена',exact:true}).click();
  await page.getByRole('button',{name:'Новая папка',exact:true}).click();
  await page.getByRole('dialog').locator('input').fill('Моя папка');
  await page.getByRole('dialog').getByRole('button',{name:'Новая папка',exact:true}).click();
  await page.locator('dialog[data-gateway-file-dialog]').waitFor({state:'hidden'});
  await page.getByText('Моя папка',{exact:true}).waitFor();
  const fileInput=page.locator('.gateway-file-toolbar input[type=file]');
  await fileInput.setInputFiles({name:'upload-roundtrip.txt',mimeType:'text/plain',buffer:Buffer.from('Upload and download fixture.')});
  await page.getByText('upload-roundtrip.txt',{exact:true}).waitFor();
  await page.getByRole('button',{name:'Действия: upload-roundtrip.txt',exact:true}).click();
  const downloaded=page.waitForEvent('download');
  await page.getByRole('menuitem',{name:'Скачать',exact:true}).click();
  const download=await downloaded;
  assert.equal(download.suggestedFilename(),'upload-roundtrip.txt');
  assert.equal(await fs.readFile(await download.path(),'utf8'),'Upload and download fixture.');
  await page.setViewportSize({width:1440,height:900});
  await geometry('desktop-files');
  await page.screenshot({path:'/qa/files-desktop.png'});
  assert.deepEqual(errors,[]);
  await fs.writeFile('/qa/files-mobile-report.json',JSON.stringify({report,errors},null,2));
  await browser.close();
})().catch(error=>{console.error(error);process.exit(1)});
