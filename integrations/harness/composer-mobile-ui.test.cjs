// Synthetic DOM contract + installed native CSS/controller, never a production chat.
const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const {execFileSync}=require('node:child_process');
const {mkdirSync}=require('node:fs');
const {resolve,join}=require('node:path');
const {chromium,expect}=require('@playwright/test');
const output=resolve('artifacts/harness-composer-mobile-20261111');
const assets='/opt/harness/node_modules/@deepseek-ai/dsh-web-frontend/dist/assets';
let browser,files;

before(async()=>{
  const hold=process.env.HARNESS_CONTAINER;
  assert(hold,'Name an explicit isolated candidate hold container');
  const info=JSON.parse(execFileSync('docker',['inspect','--format',
    '{"network":{{json .HostConfig.NetworkMode}},"readonly":{{json .HostConfig.ReadonlyRootfs}},"mounts":{{json .Mounts}},"path":{{json .Path}},"args":{{json .Args}}}',hold],{encoding:'utf8'}));
  assert.equal(info.network,'none');assert.equal(info.readonly,true);assert.deepEqual(info.mounts,[]);
  assert.match(info.path,/^(?:\/[^\s]+\/)?sleep$/);assert.equal(info.args.length,1);
  const read=path=>execFileSync('docker',['exec',hold,'cat',path],{maxBuffer:32*1024*1024});
  const names=execFileSync('docker',['exec',hold,'ls',assets],{encoding:'utf8'}).split(/\r?\n/);
  const find=pattern=>{const found=names.filter(name=>pattern.test(name));assert.equal(found.length,1);return found[0];};
  const index=find(/^index-.*\.js$/),vendor=find(/^vendor-.*\.js$/),indexCss=find(/^index-.*\.css$/),vendorCss=find(/^vendor-.*\.css$/);
  let frontend=read(`${assets}/${index}`).toString();
  const boot=[...frontend.matchAll(/const [\w$]+=globalThis\.dshDesktopBoot/g)];
  const maps=[...frontend.matchAll(/function ([\w$]+)\(\)\{return\{react:[^}]+"@deepseek-ai\/dsh-client-ui-primitives":[^}]+\}\}/g)];
  assert.equal(boot.length,1);assert.equal(maps.length,1);
  frontend=frontend.slice(0,boot[0].index)+`\nwindow.__fixtureModules=${maps[0][1]}();\n`;
  const installed=name=>read(`/opt/harness/node_modules/@deepseek-ai/${name}/lib/client.js`).toString();
  const queueSource=installed('dsh-client-ui-conversation');
  assert(queueSource.includes('gatewayPendingCorrections'));
  assert(!queueSource.includes('Корректировка ожидает обработки'),'Redundant correction label must not be shipped');
  let theme=installed('dsh-client-ui-theme');
  const boundary='\t\treturn module.exports;';assert.equal(theme.split(boundary).length,2);
  theme=theme.replace(boundary,'\t\twindow.__themeFixture={installThemeStyles,installIconSprite};\n'+boundary);
  let gateway=read('/opt/harness/node_modules/@ai-gateway/harness-ui/client.js').toString();
  const gatewayBoundary='    function apply(ctx) {';assert.equal(gateway.split(gatewayBoundary).length,2);
  gateway=gateway.replace(gatewayBoundary,'    window.__composerFixture={registerComposerLayoutUI,installComposerViewport,css};\n'+gatewayBoundary);
  const nativeCSS=['dsh-client-ui-layout','dsh-client-ui-conversation'].flatMap(name=>
    [...installed(name).matchAll(/\bconst css(?:\$\d+)? = ("(?:\\.|[^"\\])*");/g)].map(match=>JSON.parse(match[1]))).join('\n');
  assert(nativeCSS.includes('.uV2eYG_card{'));assert(nativeCSS.includes('.wSkVaW_scrollBody{'));
  files={index,vendor,indexCss,vendorCss,frontend,theme,gateway,nativeCSS,read,extra:new Map(),
    vendorJS:read(`${assets}/${vendor}`),indexCSS:read(`${assets}/${indexCss}`),vendorCSS:read(`${assets}/${vendorCss}`)};
  mkdirSync(output,{recursive:true});
  browser=await chromium.launch({headless:true});
});
after(async()=>browser?.close());

async function fixture(width=390,colorScheme='dark',{emptyChat=false}={}){
  const page=await browser.newPage({viewport:{width,height:844},hasTouch:width<=720,colorScheme});
  const errors=[],blocked=[];page.on('pageerror',error=>errors.push(error.message));
  await page.route('**/*',async route=>{
    const url=new URL(route.request().url());
    if(url.origin!=='http://fixture.invalid'){blocked.push(url.href);return route.abort();}
    if(url.pathname==='/')return route.fulfill({contentType:'text/html',body:`<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/assets/${files.vendorCss}"><link rel="stylesheet" href="/assets/${files.indexCss}"></head><body><div id="root"></div><script type="module" src="/assets/${files.index}"></script></body></html>`});
    if(/^\/assets\/(?:langs|fonts)\/[\w.-]+\.(?:js|woff2?)$/.test(url.pathname)){
      if(!files.extra.has(url.pathname))files.extra.set(url.pathname,files.read(assets+url.pathname.slice(7)));
      return route.fulfill({body:files.extra.get(url.pathname),contentType:url.pathname.endsWith('.js')?'text/javascript':'font/woff2'});
    }
    const name=url.pathname.split('/').pop(),body=name===files.index?files.frontend:name===files.vendor?files.vendorJS:name===files.indexCss?files.indexCSS:name===files.vendorCss?files.vendorCSS:null;
    if(body===null){blocked.push(url.href);return route.abort();}
    return route.fulfill({body,contentType:name.endsWith('.css')?'text/css':'text/javascript'});
  });
  await page.goto('http://fixture.invalid/');await page.waitForFunction(()=>window.__fixtureModules);
  await page.evaluate(({theme,gateway,nativeCSS,colorScheme,emptyChat})=>{
    const modules=window.__fixtureModules,React=modules.react,h=React.createElement,primitives=modules['@deepseek-ai/dsh-client-ui-primitives'];
    document.body.toggleAttribute('data-ds-dark-theme',colorScheme==='dark');document.body.setAttribute('data-gateway-harness','');
    window.__ModuleLoader__={load:({factory})=>factory(name=>{if(!modules[name])throw Error(`Missing builtin ${name}`);return modules[name];})};
    (0,eval)(theme);(0,eval)(gateway);
    const disposers=[],effect=setup=>{const dispose=setup();if(typeof dispose==='function')disposers.push(dispose);return dispose||(()=>{});};
    window.__themeFixture.installThemeStyles({effect,on(){}});window.__themeFixture.installIconSprite({effect,on(){}});
    const style=document.createElement('style');
    style.textContent=nativeCSS+'\n'+window.__composerFixture.css+`
      html,body,#root{height:100%;width:100%;margin:0;min-width:0}body{font:14px var(--dsw-font-family,system-ui);background:var(--dsw-alias-bg-base);color:var(--dsw-alias-label-primary)}button{font:inherit}
      .pI_x6G_frame{grid-template-columns:minmax(0,1fr);height:100%;width:100%;display:grid}.pI_x6G_centerCol{grid-area:1 / 1;min-height:0;min-width:0;display:flex;flex-direction:column}.fixture-message{padding:18px 22px;max-width:700px;margin:0 auto;font-size:15px;line-height:1.6}.fixture-message p{margin:0 0 14px}.fixture-user{background:var(--dsw-alias-bg-layer-2);padding:12px 16px;border-radius:8px;margin-left:auto;max-width:75%}.fixture-meta{font-size:12px;color:var(--dsw-alias-label-caption)}.fixture-model{border:0;background:transparent;color:inherit;max-width:132px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}.fixture-attachment{height:64px;margin:0 12px;display:flex;align-items:center;gap:8px;background:var(--dsw-alias-bg-layer-2);padding:0 12px;border-radius:6px}.fixture-model span{display:var(--dsh-composer-model-text-display,inline)}[data-trigger-menu]{position:absolute;bottom:100%;background:var(--dsw-specific-menu);padding:12px;border:1px solid var(--dsw-alias-border-main)}
      .ai-gateway-return-bar{position:fixed;top:4px;right:8px;z-index:45}.ai-gateway-return{display:grid;place-items:center;height:44px;color:var(--dsw-alias-state-business-primary);background:var(--dsw-alias-state-business-tertiary);border:1px solid var(--dsw-alias-border-main)}
      @media(min-width:721px){.fixture-shell-top{display:none}.wSkVaW_header{padding-top:12px}}`;
    document.head.append(style);
    const viewport=Object.assign(new EventTarget(),{height:innerHeight,offsetTop:0,scale:1});
    Object.defineProperty(window,'visualViewport',{configurable:true,value:viewport});
    let slot,sessionId='synthetic-a',attachments=false,menu=false,redraw;
    const calls={send:0,stop:0,focus:0},listeners=new Set();
    const ctx={locale:{subscribe:fn=>{listeners.add(fn);return()=>listeners.delete(fn);},getSnapshot:()=>({active:'ru'})},
      slots:{inject:(_name,setup)=>setup(),register:(options,component)=>{slot={options,component};return()=>{};}},
      sessions:{scope:id=>({get:()=>({input:{for:()=>({focus(){if(id!==sessionId)throw Error('Wrong synthetic session');calls.focus++;document.querySelector('[data-composer-input]').focus({preventScroll:true});}})}})})}};
    window.__composerFixture.registerComposerLayoutUI(ctx,primitives);
    assertSlot();function assertSlot(){if(slot?.options.name!=='conversation.input.overlay')throw Error('Missing composer overlay registration');}
    const icon=(name,size=18)=>h(primitives[name],{size});
    function Fixture(){
      const [,revision]=React.useState(0);redraw=()=>revision(value=>value+1);
      const [hasText,setHasText]=React.useState(false);
      React.useEffect(()=>setHasText(false),[sessionId]);
      const overlay=h('div',{className:'uV2eYG_overlayAnchor','data-composer-overlay':true},h(slot.component,{sessionId}),menu&&h('div',{'data-trigger-menu':true},'/ Команды'));
      const attachment=attachments&&h('div',{className:'fixture-attachment','data-fixture-attachment':true},h('span',null,'notes.md'));
      const field=h('div',{className:'uV2eYG_scroll','data-input-scroll':true},h('div',{className:'uV2eYG_grow'},h('div',{className:'uV2eYG_input','data-composer-input':true,contentEditable:true,role:'textbox','aria-label':'Сообщение',suppressContentEditableWarning:true,onInput:event=>setHasText(Boolean(event.currentTarget.textContent?.trim()))}),!hasText&&h('div',{className:'uV2eYG_placeholder','data-composer-placeholder':true},'Сообщение или задача…')));
      const controls=h('div',{className:'uV2eYG_row'},
        h('div',{className:'uV2eYG_tools'},h('button',{type:'button',className:'uV2eYG_add','aria-label':'Добавить'},icon('IconPlusOutlineMedium'))),
        h('div',{className:'uV2eYG_trailing'},h('button',{type:'button',className:'fixture-model'},'Qwen 27B Q6 ',icon('IconChevronDownOutlineRegular',12)),
          h('button',{type:'button',className:'uV2eYG_primary','aria-label':hasText||emptyChat?'Отправить сообщение':'Остановить задачу',disabled:emptyChat&&!hasText,onClick:()=>hasText?calls.send++:calls.stop++},icon(hasText||emptyChat?'IconChevronUpOutlineRegular':'IconStopFillRegular'))));
      const card=h('div',{className:'uV2eYG_card','data-composer-card':true},overlay,attachment,field,controls);
      const dock=h('div',{className:'uV2eYG_dock','data-composer-dock':true},h('span',{className:'fixture-meta'},emptyChat?'Сообщений: 0 · Контекст: 0%':'Сообщений: 12 · Контекст: 38%'));
      const composer=h('div',{className:'wSkVaW_composerSeat','data-composer-seat':''},h('div',{className:'wSkVaW_composerStack'+(emptyChat?' wSkVaW_composerHero':'')},h('div',{className:'uV2eYG_root'+(emptyChat?' uV2eYG_hero':'')},card,dock)));
      const thread=h('div',{'data-slot':'conversation.session'},h('div',{className:'wSkVaW_viewArea'},h('article',{className:'fixture-message'},
        h('p',{className:'fixture-user'},'Проверь текст и сохрани предыдущую версию.'),h('p',{className:'fixture-meta'},'Тестовый чат'),
        h('p',null,'Предыдущая версия сохранена. В следующем проходе проверю последовательность событий и ритм диалогов.'),
        h('p',null,'Точечные изменения затронут только выбранные фрагменты. Остальная часть документа останется без изменений.'),
        h('p',null,'После проверки покажу итоговый список правок.'))));
      const body=h('div',{key:sessionId,className:'wSkVaW_body','data-conversation-content':'','data-conversation-session':sessionId},h('div',{className:'wSkVaW_scrollBody','data-conversation-scroll':''},emptyChat?null:thread,composer));
      const title=h('div',{className:'wSkVaW_titleRow'},h('div',{className:'wSkVaW_titleCluster'},h('strong',null,emptyChat?'Новый чат':'Редактура документа')),h('div',{className:'wSkVaW_headerActions'},'Помощников: 1'));
      const tabs=h('nav',{className:'wSkVaW_tabs','data-conversation-tabs':true},h('div',{className:'wSkVaW_viewTabs'},['Чат','Ход выполнения','Контекст'].map((value,index)=>h('button',{key:value,className:'wSkVaW_tab '+(!index?'wSkVaW_tabActive':'')},h('span',{className:'wSkVaW_tabLabel'},value)))));
      const header=h('header',{className:'wSkVaW_header'},title,tabs);
      return h(React.Fragment,null,
        h('div',{className:'gateway-harness-mobile-title'},'DeepSeek Harness'),
        h('button',{className:'gateway-harness-menu','aria-label':'Открыть меню'},icon('IconPanelLeftOutlineRegular',22)),
        h('div',{className:'ai-gateway-return-bar'},h('button',{className:'ai-gateway-return','aria-label':'Назад'},h('span',{style:{transform:'rotate(90deg)'}},icon('IconChevronDownOutlineRegular',20)))),
        h('main',{className:'pI_x6G_frame','data-sidebar-collapsed':true},h('div',{className:'pI_x6G_centerCol'},h('section',{className:'wSkVaW_root','data-phase':emptyChat?'hero':'active'},header,body))));
    }
    const root=modules['react-dom/client'].createRoot(document.getElementById('root'));root.render(h(Fixture));
    const disposeViewport=window.__composerFixture.installComposerViewport();
    window.__ui={calls,viewport,
      setViewport(height,offsetTop=0,scale=1){Object.assign(viewport,{height,offsetTop,scale});viewport.dispatchEvent(new Event('resize'));},
      setAttachments(value){attachments=value;redraw();},setMenu(value){menu=value;redraw();},
      switchSession(){sessionId=sessionId==='synthetic-a'?'synthetic-b':'synthetic-a';redraw();},
      dispose(){root.unmount();disposeViewport();for(const dispose of disposers.reverse())dispose();style.remove();}};
  },{theme:files.theme,gateway:files.gateway,nativeCSS:files.nativeCSS,colorScheme,emptyChat});
  await page.locator('[data-composer-input]').waitFor();
  return {page,errors,blocked};
}

const draft=Array.from({length:100},(_,i)=>`Строка ${i+1}. Здесь длинный черновик сообщения.`).join('\n');
async function dimensions(page){return page.evaluate(()=>{
  const box=selector=>{const r=document.querySelector(selector).getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height,bottom:r.bottom};};
  return {card:box('[data-composer-card]'),scroll:box('[data-input-scroll]'),chat:box('[data-conversation-scroll]'),
    full:document.querySelector('[data-input-scroll]').scrollHeight,overflow:document.documentElement.scrollWidth>innerWidth+1};
});}
async function assertFoldPosition(page){
  const target=await page.locator('[data-gateway-composer-toggle]').boundingBox();
  const card=await page.locator('[data-composer-card]').boundingBox();
  assert(target&&card);assert(target.width>=44&&target.height>=44);
  assert(Math.abs(target.x+target.width-card.x-card.width)<=1,'Fold button must align with the right corner');
  assert(target.y+target.height<=card.y-7,'Fold button needs a separate tap gap above the composer');
  assert(target.y>=0,'Fold target must stay on screen');
}

for(const color of ['dark','light'])test(`mobile composer preview, scrolling and fold lifecycle (${color})`,async()=>{
  const {page,errors,blocked}=await fixture(390,color);
  try{
    const editor=page.locator('[data-composer-input]'),toggle=page.locator('[data-gateway-composer-toggle]');
    await editor.fill('Уточни формулировку в последнем абзаце.');
    await expect(toggle).toBeHidden();
    await page.evaluate(()=>window.__ui.setViewport(400));
    await expect(page.locator('body')).toHaveAttribute('data-gateway-keyboard-open','');
    // Capture the latest reply; native auto-follow itself is outside this DOM fixture.
    await page.locator('[data-conversation-scroll]').evaluate(el=>{el.scrollTop=el.scrollHeight;});
    let size=await dimensions(page);assert(size.card.y-size.chat.y>=100,JSON.stringify(size));assert(size.card.bottom<=400);assert(!size.overflow);
    await page.screenshot({path:join(output,`keyboard-short-${color}.png`),clip:{x:0,y:0,width:390,height:400}});
    await editor.fill(draft);await expect(toggle).toBeVisible();
    await assertFoldPosition(page);
    await page.locator('[data-conversation-scroll]').evaluate(el=>{el.scrollTop=el.scrollHeight;});
    const originalHTML=await editor.evaluate(el=>el.innerHTML);
    size=await dimensions(page);assert(size.scroll.height<=81);assert(size.full>size.scroll.height*5);
    await editor.evaluate(el=>{window.__editorIdentity=el;});
    await page.locator('[data-input-scroll]').evaluate(el=>{el.scrollTop=0;});
    await page.locator('[data-input-scroll]').hover();await page.mouse.wheel(0,240);
    await expect.poll(()=>page.locator('[data-input-scroll]').evaluate(el=>el.scrollTop)).toBeGreaterThan(0);
    await page.screenshot({path:join(output,`keyboard-long-${color}.png`),clip:{x:0,y:0,width:390,height:400}});
    await toggle.click();await expect(toggle).toHaveAttribute('aria-expanded','false');
    assert.equal(await toggle.textContent(),'','Folded control must be icon-only');
    await expect(toggle).toHaveAttribute('aria-label','Развернуть сообщение');
    await expect(toggle).toHaveAttribute('title','Развернуть сообщение');
    const target=await toggle.boundingBox();assert(target.width>=44&&target.height>=44);
    await assertFoldPosition(page);
    assert.equal(await editor.evaluate(el=>el===window.__editorIdentity),true);assert.equal(await editor.evaluate(el=>el.innerHTML),originalHTML);
    await expect(page.getByRole('button',{name:'Отправить сообщение',exact:true})).toBeVisible();
    assert.equal(await page.locator('[data-composer-card] .uV2eYG_primary').count(),1,'Root composer must not show a duplicate primary action');
    await page.evaluate(()=>window.__ui.setViewport(844));
    await page.screenshot({path:join(output,`collapsed-${color}.png`)});
    await toggle.click();await expect(toggle).toHaveAttribute('aria-expanded','true');
    await expect(editor).toBeFocused();assert.equal(await editor.evaluate(el=>el.innerHTML),originalHTML);
    await page.evaluate(()=>window.__ui.setViewport(844));
    size=await dimensions(page);assert(size.scroll.height<=169);assert(size.card.y-size.chat.y>=100);assert(!size.overflow);
    await page.screenshot({path:join(output,`long-draft-${color}.png`)});
    await page.evaluate(()=>window.__ui.setAttachments(true));
    await expect(page.locator('[data-fixture-attachment]')).toBeVisible();
    await assertFoldPosition(page);
    await page.evaluate(()=>window.__ui.setMenu(true));await expect(toggle).toBeHidden();
    await page.evaluate(()=>window.__ui.setMenu(false));await expect(toggle).toBeVisible();
    await toggle.click();await expect(toggle).toHaveAttribute('aria-expanded','false');
    await editor.evaluate(el=>{el.textContent='Короткий текст';el.dispatchEvent(new InputEvent('input',{bubbles:true,inputType:'insertReplacementText'}));});
    await expect(page.locator('[data-composer-card]')).not.toHaveAttribute('data-gateway-composer-collapsed','');
    await expect(toggle).toBeHidden();
    assert.equal(await page.locator('[data-input-scroll]').evaluate(el=>el.inert),false);
    await editor.fill('');
    await expect(page.getByRole('button',{name:'Остановить задачу',exact:true})).toBeVisible();
    await editor.fill(draft);await expect(toggle).toBeVisible();await toggle.click();
    await page.setViewportSize({width:1440,height:900});
    await expect(page.locator('[data-composer-card]')).not.toHaveAttribute('data-gateway-composer-collapsed','');
    assert.equal(await page.locator('[data-input-scroll]').evaluate(el=>el.inert),false);
    await page.setViewportSize({width:390,height:844});await page.evaluate(()=>window.__ui.setViewport(844));
    await expect(toggle).toBeVisible();await toggle.click();await page.evaluate(()=>window.__ui.switchSession());
    await expect(page.locator('[data-composer-card]')).not.toHaveAttribute('data-gateway-composer-collapsed','');
    assert.equal(await editor.textContent(),'');assert.equal(await page.locator('[data-input-scroll]').evaluate(el=>el.inert),false);
    assert.deepEqual(await page.evaluate(()=>({send:window.__ui.calls.send,stop:window.__ui.calls.stop})),{send:0,stop:0});
    await page.evaluate(()=>window.__ui.dispose());
    assert.deepEqual(errors,[]);assert.deepEqual(blocked,[]);
  }finally{await page.close();}
});

for(const [width,height] of [[320,400],[640,360],[1440,900]])test(`composer bounds at ${width}x${height}`,async()=>{
  const {page,errors,blocked}=await fixture(width,'dark');
  try{
    await page.setViewportSize({width,height:width<=720?844:900});
    await page.locator('[data-composer-input]').fill(draft);
    await page.evaluate(height=>window.__ui.setViewport(height),height);
    const size=await dimensions(page);assert(!size.overflow);assert(size.card.bottom<=height+1,JSON.stringify(size));
    if(width<=720){assert(size.scroll.height<=81);await assertFoldPosition(page);const target=await page.locator('[data-gateway-composer-toggle]').boundingBox();assert(target.y-size.chat.y>=56,JSON.stringify(size));}
    else{await expect(page.locator('[data-gateway-composer-toggle]')).toBeHidden();assert(size.scroll.height>=200);}
    await page.screenshot({path:join(output,`bounds-${width}.png`),clip:{x:0,y:0,width,height}});
    assert.deepEqual(errors,[]);assert.deepEqual(blocked,[]);
  }finally{await page.close();}
});

for(const width of [320,390])for(const color of ['dark','light'])test(`empty chat has a usable tap-to-type area at ${width}px (${color})`,async()=>{
  const {page,errors,blocked}=await fixture(width,color,{emptyChat:true});
  try{
    const editor=page.locator('[data-composer-input]'),toggle=page.locator('[data-gateway-composer-toggle]');
    await expect(page.locator('[data-composer-placeholder]')).toBeVisible();
    await expect(toggle).toBeHidden();
    await expect(page.locator('[data-composer-card]')).not.toHaveAttribute('data-gateway-composer-collapsed','');
    const initial=await editor.boundingBox();assert(initial.height>=96,'Empty editor must reserve room for typing, not only the model toolbar');
    const initialCard=await page.locator('[data-composer-card]').boundingBox();
    assert(initialCard.y+initialCard.height>=844-60,'Empty chat input must sit at the bottom, not in the center');
    await page.screenshot({path:join(output,`empty-chat-${width}-${color}.png`)});
    await editor.click({position:{x:20,y:initial.height-12}});
    await expect(editor).toBeFocused();
    await page.keyboard.type('Ready to write');
    assert.equal(await editor.textContent(),'Ready to write');
    await expect(toggle).toBeHidden();
    await page.evaluate(()=>window.__ui.setViewport(400));
    await expect(page.locator('body')).toHaveAttribute('data-gateway-keyboard-open','');
    assert((await editor.boundingBox()).height>=64,'The empty/short keyboard editor must remain directly tappable');
    await editor.fill('');await expect(page.locator('[data-composer-placeholder]')).toBeVisible();
    await expect(toggle).toBeHidden();assert((await editor.boundingBox()).height>=64);
    const keyboardCard=await page.locator('[data-composer-card]').boundingBox();
    assert(keyboardCard.y+keyboardCard.height<=400&&keyboardCard.y+keyboardCard.height>=400-24,'Empty chat input must stay directly above the keyboard');
    await page.screenshot({path:join(output,`empty-keyboard-${width}-${color}.png`),clip:{x:0,y:0,width,height:400}});
    assert.deepEqual(await page.evaluate(()=>({send:window.__ui.calls.send,stop:window.__ui.calls.stop})),{send:0,stop:0});
    assert.deepEqual(errors,[]);assert.deepEqual(blocked,[]);
  }finally{await page.close();}
});

test('empty desktop chat keeps the input at the bottom after a window resize',async()=>{
  const {page,errors,blocked}=await fixture(1440,'dark',{emptyChat:true});
  try{
    const card=page.locator('[data-composer-card]');
    const box=await card.boundingBox();assert(box.y+box.height>=844-60&&box.y+box.height<=844);assert(box.width>=600,'Desktop preview must use a full conversation column, not an implicit sidebar track');
    await page.screenshot({path:join(output,'empty-chat-1440-dark.png')});
    await page.setViewportSize({width:1440,height:500});
    const shorter=await card.boundingBox();assert(shorter.y+shorter.height>=500-60&&shorter.y+shorter.height<=500);
    await expect(page.locator('[data-composer-input]')).toBeVisible();
    assert.deepEqual(errors,[]);assert.deepEqual(blocked,[]);
  }finally{await page.close();}
});
