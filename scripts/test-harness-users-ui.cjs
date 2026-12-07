const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const {mkdir,writeFile}=require('node:fs/promises');
(async()=>{
 const output='/work/artifacts/harness-users-ui-20261028';await mkdir(output,{recursive:true});
 const browser=await chromium.launch({headless:true});
 try{
  for(const [name,width,height]of [['mobile',390,844],['desktop',1440,1000]]){
   const page=await browser.newPage({viewport:{width,height}}),errors=[];
   page.on('pageerror',error=>errors.push(error.message));
   await page.goto('http://127.0.0.1:8096/harness/',{waitUntil:'networkidle'});
   await page.waitForTimeout(1500);
   await page.screenshot({path:output+'/'+name+'.png',fullPage:true});
   const body=await page.locator('body').innerText();
   await writeFile(output+'/'+name+'.txt',body);
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1),false,'horizontal page overflow');
   assert.equal(errors.length,0,errors.join('\n'));
   const composer=page.locator('textarea,[contenteditable="true"]').first();
   if(await composer.count())await composer.fill('Synthetic UI verification, do not submit');
   await page.screenshot({path:output+'/'+name+'-composer.png',fullPage:true});
   assert.match(await page.locator('body').innerText(),/Загруженные файлы хранятся 24 часа/);
   await page.close();
  }
  console.log('PASS: mobile 390px and desktop 1440px, retention notice visible, no horizontal overflow or JavaScript errors. No messages submitted.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
