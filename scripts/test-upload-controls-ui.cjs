const {chromium,expect}=require('@playwright/test');
const {readFile,mkdir,writeFile}=require('node:fs/promises');

(async()=>{
 const base='http://127.0.0.1:18088',output='artifacts/upload-controls-qa';await mkdir(output,{recursive:true});
 const boot=await(await fetch('http://127.0.0.1:18089/session?host=127.0.0.1%3A18088',{headers:{Authorization:'Bearer '+'b'.repeat(64)}})).json();
 const attachment=await readFile(output+'/attachment.js','utf8');
 const begin=attachment.indexOf('\t\tfunction FileCard({'),end=attachment.indexOf('\n\t\t//#endregion',begin);
 const card=attachment.slice(begin,end);
 const meter=(await readFile('integrations/harness/ui/upload-meter.mjs','utf8')).replaceAll('export function ','function ');
 const files=await readFile('integrations/harness/ui/files-client.js','utf8');
 const upload=(await readFile('integrations/harness/ui/workspace-upload-client.mjs','utf8')).replace('export function ','function ');
 const translations=JSON.parse(await readFile('integrations/harness/ui/ru-files.json','utf8')).gatewayFiles;
 const browser=await chromium.launch();
 const results=[];
 try{for(const width of [390,1440]){
  const context=await browser.newContext({viewport:{width,height:900}});
  const [name,...value]=boot.cookie.split(';')[0].split('=');await context.addCookies([{name,value:value.join('='),url:base}]);
  const page=await context.newPage(),errors=[];page.on('pageerror',error=>errors.push(error.message));
  await page.addInitScript(()=>{
   let loader;Object.defineProperty(window,'__ModuleLoader__',{configurable:true,get:()=>loader,set:value=>{loader=value;const create=value.create;value.create=function(...args){const result=create.apply(this,args);window.__qaModules=result;return result;};}});
  });
  await page.goto(base);await page.waitForFunction(()=>!!window.__qaModules);
  await page.evaluate(({meter,card,files,upload,translations})=>{
   const require=window.__qaModules.makeRequire('upload-control-qa',new Set());
   const React=require('react'),DOM=require('react-dom/client'),jsx=require('react/jsx-runtime'),primitives=require('@deepseek-ai/dsh-client-ui-primitives');
   require('@deepseek-ai/dsh-client-ui-attachment');
   const Card=new Function('react','react_jsx_runtime','_deepseek_ai_dsh_client_ui_primitives','FileCard_module_css_default',meter+'\n'+card+'\nreturn FileCard;')(React,jsx,primitives,new Proxy({},{get:(_,key)=>'gSkjMW_'+key}));
   let Toolbar;
   const ctx={effect:fn=>fn(),locale:{register(){},bind:()=>((key,args={})=>{let text=translations[key]??key;for(const [name,value]of Object.entries(args))text=text.replaceAll('{'+name+'}',value);return text;}),subscribe:()=>()=>{},getSnapshot:()=>({active:'ru'})},slots:{inject:(name,fn)=>fn(),register:(meta,component)=>{if(meta.id==='gateway.files-toolbar')Toolbar=component;}}};
   new Function('React','ctx','primitives',meter+'\n'+upload+'\n'+files+'\nregisterWorkspaceFilesUI(ctx,primitives);')(React,ctx,primitives);
   window.__qaSends=0;window.__qaAborts=0;window.__qaNativeCancel=0;
   window.XMLHttpRequest=class{
    constructor(){this.upload={};}open(){}setRequestHeader(){}
    send(file){window.__qaSends++;let loaded=0;this.timer=setInterval(()=>{loaded=Math.min(file.size,loaded+file.size/30);this.upload.onprogress?.({loaded,total:file.size,lengthComputable:true});},300);}
    abort(){clearInterval(this.timer);window.__qaAborts++;this.onabort?.();}
   };
   const root=document.createElement('div');root.id='upload-qa';root.style.cssText='position:fixed;inset:0;z-index:2147483647;background:#191b20;color:#eee;padding:24px;overflow:auto;box-sizing:border-box;font:14px sans-serif';document.body.append(root);
   function Native(){const [value,setValue]=React.useState(0);React.useEffect(()=>{const timer=setInterval(()=>setValue(x=>Math.min(.9,x+.03)),300);return()=>clearInterval(timer);},[]);return React.createElement(Card,{name:'Большой файл для проверки.zip',bytes:524288000,state:'uploading',progress:value,labels:{uploading:'Загрузка',remove:'Удалить',label:'Файл'},onRemove:()=>{window.__qaNativeCancel++;}});}
   DOM.createRoot(root).render(React.createElement(React.Fragment,null,
    React.createElement('h2',null,'Вложение'),React.createElement('section',{id:'native'},React.createElement(Native)),
    React.createElement('h2',null,'Файлы'),React.createElement('section',{id:'workspace'},React.createElement(Toolbar,{sessionId:'test-session',absolutePath:'/workspace'}))));
  },{meter,card,files,upload,translations});
  await page.locator('#workspace input[type=file]').setInputFiles([{name:'Файл с длинным названием.zip',mimeType:'application/zip',buffer:Buffer.alloc(1024*1024)},{name:'queued.zip',mimeType:'application/zip',buffer:Buffer.alloc(10)}]);
  await expect(page.locator('#workspace .gateway-upload-metrics')).toContainText('осталось');
  await expect(page.locator('#native')).toContainText('осталось');
  const metrics=await page.locator('#native .gSkjMW_meta').innerText();if(metrics.includes('\\n'))throw new Error('Literal newline escape in card');
  await page.screenshot({path:output+'/controls-'+width+'.png'});
  await page.locator('#workspace').getByRole('button',{name:'Отменить загрузку'}).click();
  await expect(page.locator('#workspace')).toContainText('Загрузка отменена');
  await expect(page.locator('#workspace').getByRole('button',{name:'Загрузить файлы'})).toBeEnabled();
  await page.locator('#native').getByRole('button',{name:'Отменить загрузку'}).click();
  const state=await page.evaluate(()=>({sends:window.__qaSends,aborts:window.__qaAborts,nativeCancel:window.__qaNativeCancel,overflow:document.querySelector('#upload-qa').scrollWidth>innerWidth}));
  expect(state).toEqual({sends:1,aborts:1,nativeCancel:1,overflow:false});expect(errors).toEqual([]);results.push({width,...state});await context.close();
 }}finally{await browser.close();}
 await writeFile(output+'/report.json',JSON.stringify(results,null,2));console.log(JSON.stringify(results));
})().catch(error=>{console.error(error);process.exitCode=1;});
