const { chromium, expect } = require('/opt/ai-gateway-ui-tests/node_modules/@playwright/test');

(async () => {
  const browser = await chromium.launch({ headless:true, args:['--no-sandbox'] });
  const page = await browser.newPage({ viewport:{width:390,height:844}, hasTouch:true, isMobile:true, locale:'ru-RU', colorScheme:'dark' });
  const errors=[]; page.on('pageerror', error => errors.push(error.message));
  const summaryMarkdown='## Primary Request and Intent\n- Verify a neutral document review.\n\n## Progress\n- Two sample replies completed.\n\n## Next Steps\n- Continue the verification.';
  let releasePending = () => {};
  let firstSession, listAttempts=0, deleteAttempts=0;
  let holdList=false, releaseList, markListHeld;
  const listHeld=new Promise(resolve => { markListHeld=resolve; });
  const heldList=new Promise(resolve => { releaseList=resolve; });
  const memoryRequests=[];
  await page.route('**/api/gateway-chat-memory/manage', async route => {
    const request=route.request().postDataJSON(); memoryRequests.push(request);
    if (!firstSession && request.action === 'list') firstSession=request.sessionId;
    if (request.action === 'list') {
      if (request.sessionId !== firstSession) return route.fulfill({json:{ok:true,value:{records:[],nextCursor:null}}});
      if (holdList) { markListHeld(); await heldList; return route.fulfill({json:{ok:true,value:{records:[{id:'stale',text:'Stale synthetic fact'}],nextCursor:null}}}).catch(() => {}); }
      if (request.cursor === 0 && ++listAttempts === 1) return route.fulfill({status:500,json:{ok:false}});
      if (deleteAttempts >= 2 && request.cursor === 0) return route.fulfill({json:{ok:true,value:{records:[{id:'synthetic-2',text:'Another synthetic fact',createdAt:'2026-01-02T00:00:00Z'}],nextCursor:null}}});
      return route.fulfill({json:{ok:true,value:request.cursor === 0 ? {records:[{id:'synthetic-1',text:'Synthetic saved fact',createdAt:'2026-01-01T00:00:00Z'}],nextCursor:50} : {records:[{id:'synthetic-2',text:'Another synthetic fact',createdAt:'2026-01-02T00:00:00Z'}],nextCursor:null}}});
    }
    if (request.action === 'delete') {
      if (++deleteAttempts === 1) return route.fulfill({status:500,json:{ok:false}});
      return route.fulfill({json:{ok:true,value:{deleted:true}}});
    }
    return route.fulfill({status:400,json:{ok:false}});
  });
  async function openMemory() {
    const tab=page.getByRole('tab',{name:'Память чата',exact:true});
    if(await tab.isVisible()) await tab.click();
    else { await page.getByRole('button',{name:'Другие вкладки чата'}).click(); await page.getByText('Память чата',{exact:true}).click(); }
  }
  try {
    await page.goto('http://gateway-fixture:3089/harness/');
    await page.locator('body[data-gateway-harness]').waitFor();
    const welcome=page.getByRole('button',{name:/^(Продолжить|Continue)$/});
    await page.waitForTimeout(1200); if(await welcome.isVisible()) await welcome.click();
    await page.locator('input[type=file]').first().setInputFiles({name:'memory-fixture.txt',mimeType:'text/plain',buffer:Buffer.from('Synthetic context only.')});
    const composer=page.locator('[data-composer-input]');
    await expect(composer).toHaveAttribute('contenteditable','true',{timeout:20000});
    await composer.fill('Synthetic test text. '.repeat(100));
    await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
    await expect(page.getByText('Neutral verification complete.',{exact:true})).toBeVisible({timeout:30000});
    await expect(page.getByRole('button',{name:'Отправить сообщение',exact:true})).toBeVisible({timeout:20000});
    await openMemory();
    const facts=page.locator('.gateway-chat-memory-facts');
    await expect(facts.getByRole('alert')).toContainText('Не удалось загрузить');
    await facts.getByRole('button',{name:'Повторить'}).click();
    await expect(facts.getByText('Synthetic saved fact')).toBeVisible();
    await facts.getByRole('button',{name:'Загрузить ещё'}).click();
    await expect(facts.getByText('Another synthetic fact')).toBeVisible();
    const firstFact=facts.locator('li').filter({hasText:'Synthetic saved fact'});
    await firstFact.getByRole('button',{name:'Удалить',exact:true}).click();
    await firstFact.getByRole('button',{name:'Отмена'}).click();
    expect(deleteAttempts).toBe(0);
    await firstFact.getByRole('button',{name:'Удалить',exact:true}).click();
    await firstFact.getByRole('button',{name:'Удалить факт'}).click();
    await expect(facts.getByRole('alert')).toContainText('Не удалось удалить');
    await firstFact.getByRole('button',{name:'Удалить факт'}).click();
    await expect(firstFact).toHaveCount(0);
    expect(memoryRequests.filter(request => request.action === 'list').map(request => [request.sessionId,request.limit,request.cursor])).toEqual([[firstSession,50,0],[firstSession,50,0],[firstSession,50,50],[firstSession,50,0]]);
    await expect(page.locator('[data-gateway-chat-memory]').getByText('В этом чате ещё нет сохранённого резюме после сжатия.')).toBeVisible();
    await page.getByRole('tab',{name:'Чат',exact:true}).click();
    await expect(composer).toBeVisible();
    await composer.fill('/compact');
    await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
    await expect(page.getByText(/Контекст сокращён|Сокращено записей истории|Compacted/).first()).toBeVisible({timeout:30000});
    await openMemory();
    const panel=page.locator('[data-gateway-chat-memory]');
    await expect(panel.getByRole('heading',{name:'Резюме после сжатия',exact:true})).toBeVisible();
    const summary=panel.locator('.gateway-chat-memory-summary');
    await expect(summary.getByRole('heading',{name:'Primary Request and Intent',level:2,exact:true})).toBeVisible({timeout:10000});
    await expect(summary.getByRole('heading',{name:'Progress',level:2,exact:true})).toBeVisible();
    await expect(summary.getByRole('heading',{name:'Next Steps',level:2,exact:true})).toBeVisible();
    await expect(summary.locator('ul')).toHaveCount(3);
    await expect(summary.locator('ul > li')).toHaveText(['Verify a neutral document review.','Two sample replies completed.','Continue the verification.']);
    await expect(panel.getByText(/не заменяет полную историю/)).toBeVisible();
    await expect(panel.getByText(/Общая память Mnemon/)).toBeVisible();
    await expect(composer).not.toBeVisible();
    await page.screenshot({path:'/qa/harness-chat-memory-mobile.png'});
    await page.evaluate(() => Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async text => { window.__syntheticCopiedSummary=text; }}}));
    await panel.getByRole('button',{name:'Копировать резюме'}).click();
    await expect(panel.getByText('Резюме скопировано',{exact:true})).toBeVisible();
    expect(await page.evaluate(() => window.__syntheticCopiedSummary)).toBe(summaryMarkdown);
    await page.evaluate(() => Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async()=>{throw new Error('fixture denied');}}}));
    await panel.getByRole('button',{name:'Копировать резюме'}).click();
    await expect(panel.getByText('Текст выделен. Скопируйте его через меню устройства.')).toBeVisible();
    expect(await page.evaluate(() => getSelection().toString())).toContain('Verify a neutral document review');
    expect(await page.evaluate(() => { const selection=getSelection(); return selection.rangeCount === 1 && document.querySelector('.gateway-chat-memory-summary').contains(selection.getRangeAt(0).commonAncestorContainer); })).toBe(true);
    for(const width of [320,360,390,430,1440]) {
      await page.setViewportSize({width,height:844});
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true);
      if(width <= 430) for(const label of ['Чат','Ход выполнения','Память чата']) {
        const tab=page.getByRole('tab',{name:label,exact:true});
        await expect(tab).toBeVisible();
        const box=await tab.boundingBox(); expect(box.x).toBeGreaterThanOrEqual(0); expect(box.x+box.width).toBeLessThanOrEqual(width); expect(box.height).toBeGreaterThanOrEqual(44); expect(box.width).toBeGreaterThanOrEqual(44);
        const visible=await tab.evaluate(el => { const rect=el.getBoundingClientRect(), parent=el.closest('[data-conversation-tabs]').getBoundingClientRect(); return { left:rect.left, right:rect.right, parentLeft:parent.left, parentRight:parent.right }; });
        expect(visible.left>=visible.parentLeft && visible.right<=visible.parentRight+1,`${label} at ${width}: ${JSON.stringify(visible)}`).toBe(true);
      }
      if(width === 320) await page.screenshot({path:'/qa/harness-chat-memory-320.png'});
    }
    await page.setViewportSize({width:390,height:844});
    holdList=true;
    await page.reload();
    await page.locator('body[data-gateway-harness]').waitFor();
    await page.waitForTimeout(500);
    if(!await page.locator('[data-gateway-chat-memory]').isVisible()) {
      await openMemory();
    }
    await Promise.race([listHeld,new Promise((_,reject) => setTimeout(() => reject(new Error('Synthetic list request was not held')),10000))]);
    await expect(page.locator('[data-gateway-chat-memory]').getByText(/Verify a neutral document review/)).toBeVisible({timeout:15000});
    await page.evaluate(() => Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:() => new Promise((resolve,reject) => { window.__rejectSyntheticCopy=reject; })}}));
    await page.locator('[data-gateway-chat-memory]').getByRole('button',{name:'Копировать резюме'}).click();
    await page.getByRole('button',{name:'Открыть меню',exact:true}).click();
    await page.getByRole('button',{name:'Новый чат',exact:true}).first().click();
    await page.waitForTimeout(1500);
    if(await page.getByRole('button',{name:'Закрыть меню',exact:true}).isVisible()) await page.getByRole('button',{name:'Закрыть меню',exact:true}).click();
    await composer.fill('Second unrelated synthetic chat.');
    await page.getByRole('button',{name:'Отправить сообщение',exact:true}).click();
    await expect(page.getByText('Neutral verification complete.',{exact:true})).toBeVisible({timeout:30000});
    await openMemory();
    releaseList();
    await expect(page.locator('[data-gateway-chat-memory]').getByText('В этом чате ещё нет сохранённого резюме после сжатия.')).toBeVisible();
    await expect(page.locator('[data-gateway-chat-memory]').getByText(/Verify a neutral document review/)).toHaveCount(0);
    await expect(page.locator('.gateway-chat-memory-facts').getByText('В этом чате пока нет сохранённых фактов.')).toBeVisible();
    await expect(page.locator('.gateway-chat-memory-facts').getByText('Synthetic saved fact')).toHaveCount(0);
    await expect(page.locator('.gateway-chat-memory-facts').getByText('Stale synthetic fact')).toHaveCount(0);
    await page.evaluate(() => window.__rejectSyntheticCopy(new Error('fixture delayed failure')));
    await expect(page.locator('[data-gateway-chat-memory]').getByText('Текст выделен. Скопируйте его через меню устройства.')).toHaveCount(0);
    if (process.env.HARNESS_MARKDOWN_ONLY === '1') { console.log('Markdown rendering, copying, responsive layout and chat isolation verified.'); return; }
    await page.getByRole('button',{name:'Открыть правую панель',exact:true}).click();
    await page.locator('[data-sidebar-right-guide-entry="files"]').click();
    await page.locator('[data-files-state="tree"]').waitFor();
    const filename=`privacy-pending-fixture-${Date.now()}.txt`;
    await page.locator('.gateway-file-toolbar input[type=file]').setInputFiles({name:filename,mimeType:'text/plain',buffer:Buffer.from('Only synthetic editor content.')});
    await page.getByRole('button',{name:filename,exact:true}).waitFor();
    async function openEditor() {
      await page.getByRole('button',{name:'Действия: '+filename,exact:true}).click();
      await page.getByRole('menuitem',{name:'Редактировать текст',exact:true}).click();
      await page.locator('dialog[data-gateway-file-dialog="edit"] textarea').waitFor();
    }
    await openEditor();
    const edit=page.locator('dialog[data-gateway-file-dialog="edit"]');
    await edit.locator('textarea').fill('Synthetic pending save.');
    let releaseSave, markHeld;
    const held=new Promise(resolve => { releaseSave=resolve; });
    releasePending=releaseSave;
    const requestHeld=new Promise(resolve => { markHeld=resolve; });
    await page.route('**/api/gateway-files/manage',async route => {
      if(route.request().postDataJSON()?.action === 'save') { markHeld(); await held; await route.fulfill({status:200,json:{ok:true,value:{}}}); }
      else await route.continue();
    });
    await edit.getByRole('button',{name:'Сохранить',exact:true}).click();
    await Promise.race([requestHeld,new Promise((_,reject) => setTimeout(() => reject(new Error('Synthetic save was not submitted')),10000))]);
    await page.locator('.gateway-harness-menu').evaluate(el => el.click());
    await page.waitForTimeout(250);
    await page.locator('.pI_x6G_sidebarCol').getByText('Synthetic test text. Synthetic test',{exact:false}).first().evaluate(el => el.click());
    await expect(edit).not.toBeVisible({timeout:10000});
    if(await page.getByRole('button',{name:'Закрыть меню',exact:true}).isVisible()) await page.getByRole('button',{name:'Закрыть меню',exact:true}).click();
    await page.getByRole('button',{name:'Открыть правую панель',exact:true}).click();
    await page.locator('[data-sidebar-right-guide-entry="files"]').click();
    await page.locator('[data-files-state="tree"]').waitFor();
    await openEditor();
    releaseSave();
    await page.waitForTimeout(500);
    await expect(edit).toBeVisible();
    await edit.getByRole('button',{name:'Отмена',exact:true}).click();
    expect(errors).toEqual([]);
    console.log('Chat isolation, pending file save, compaction and mobile geometry verified with synthetic data.');
  } finally { releaseList(); releasePending(); await browser.close(); }
})().catch(error => {console.error(error);process.exitCode=1;});
