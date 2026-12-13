const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { assertNoViewportOverflow, expectFocusInside, settlePage } = require("./helpers.cjs");
const sourceID = "job-image-completed", childID = "repeat-generation-child-0001";
const prefix = "/generate/jobs/repeat/";
const checkView = (source = sourceID) => ({
  version:1, source_id:source, state:"ready", message:"Параметры и текущие файлы совпадают. Подтвердите новый запуск.",
  seed:"9223372036854775806", model:"Krea2 / Raw INT8 Mixed", workflow:"PhotoFlow Krea2", template_id:"text-to-image", prompt:"Портрет у окна, естественная кожа, мягкий дневной свет.",
  recorded:true, files_observed:true, confirmation:"browser-test-token", expires_at:Date.now()+300000,
  differences:[], warnings:["Повтор использует те же параметры. Побитовое совпадение результата не гарантируется."], assets:[],
  quota_known:true, quota:{image:{daily_limit:12,daily_remaining:4,total_limit:100,total_remaining:70}},
  source:{job_id:source,media:[{id:901,url:"/preview/studio-result.jpg",filename:"portrait.jpg",media_type:"image",expires_unix:Date.now()+3600000}]},
});
const accepted = body => ({accepted:true,source_id:body.get("source_job_id"),request_id:body.get("client_request_id"),job_id:childID});
const dialog = page => page.locator("#generation-repeat");
async function open(page) {
  await page.goto("/preview/generate"); await settlePage(page);
  await page.evaluate(() => { window.AIGatewayGeneration.openRepeat = window.AIGatewayGeneration.openCheckedRepeat; });
  if (await page.locator("#studio-result-tab").isVisible()) await page.locator("#studio-result-tab").click();
  const card=page.locator(`[data-job-id="${sourceID}"]`);
  const history=page.locator("#generation-history-toggle");
  if (await history.getAttribute("aria-expanded") === "false") await history.click();
  await page.locator(`[data-recent-key="job:${sourceID}"]`).click();
  await card.getByRole("button",{name:"Повторить",exact:true}).click();
  await expect(dialog(page)).toBeVisible();
}
test.beforeEach(async ({page})=>{
  await page.addInitScript(()=>{window.EventSource=class extends EventTarget {close(){}};});
  page.on("pageerror",error=>{throw error;});
  await page.route(`**${prefix}check`,route=>route.fulfill({json:checkView(new URLSearchParams(route.request().postData()).get("source_job_id"))}));
});

test("repeat preserves the studio draft, shows actual media and needs explicit confirmation",async({page},info)=>{
  const sends=[]; let regularSends=0;
  await page.route(`**${prefix}submit`,route=>{const body=new URLSearchParams(route.request().postData());sends.push(body);return route.fulfill({json:accepted(body)});});
  await page.route("**/generate/run",route=>{regularSends++;return route.abort();});
  await open(page); const panel=dialog(page);
  const before=await page.locator("#generation-form").evaluate(form=>Array.from(new FormData(form).entries()).filter(([,v])=>typeof v==="string"));
  await expect(panel).toContainText("9223372036854775806"); await expect(panel).toContainText("сегодня осталось 4 из 12");
  await expect.poll(()=>panel.locator("img").evaluate(img=>img.complete && img.naturalWidth>0)).toBe(true);
  for(const theme of ["dark","light"]) {
    await page.emulateMedia({colorScheme:theme}); await assertNoViewportOverflow(page,`Repeat ${theme}`);
    const footer=await panel.locator("footer").boundingBox(); expect(footer.y+footer.height).toBeLessThanOrEqual(page.viewportSize().height);
    await page.screenshot({path:info.outputPath(`generation-repeat-${theme}.png`),animations:"disabled"});
  }
  const violations=(await new AxeBuilder({page}).include("#generation-repeat").analyze()).violations.filter(v=>["critical","serious"].includes(v.impact)); expect(violations).toEqual([]);
  expect(sends).toHaveLength(0); expect(regularSends).toBe(0);
  await panel.locator("[data-repeat-submit]").click(); await expect(panel.locator("[data-repeat-task]")).toHaveAttribute("href",/task=generation%3Arepeat-generation-child-0001/);
  expect(sends).toHaveLength(1); expect(regularSends).toBe(0);
  const after=await page.locator("#generation-form").evaluate(form=>Array.from(new FormData(form).entries()).filter(([,v])=>typeof v==="string")); expect(after).toEqual(before);
  await page.keyboard.press("Escape"); await expect(panel).not.toBeVisible();
  await expect(page.locator(`[data-job-id="${sourceID}"]`).getByRole("button",{name:"Повторить",exact:true})).toBeFocused();
  await expect(panel.locator("img,video")).toHaveCount(0);
});

test("human and technical changes, long file names and keyboard fit 320px",async({page},info)=>{
  await page.setViewportSize({width:320,height:568});
  const data=checkView(); data.state="changed"; data.message="Файл модели изменился. Проверьте различия перед новым запуском.";
  data.model="Krea2/"+"model_name_".repeat(18)+".safetensors";
  data.differences=[{kind:"parameter",label:"Шаги",before:"8",after:"12"},{kind:"file",label:"Контрольная сумма модели",before:"a".repeat(64),after:"b".repeat(64),technical:true}];
  await page.route(`**${prefix}check`,route=>route.fulfill({json:data}));
  await open(page); const panel=dialog(page);
  await expect(panel.locator("[data-repeat-differences]")).toContainText("Будет");
  await panel.locator("[data-repeat-technical] summary").click();
  await expect(panel.locator("[data-repeat-technical]")).toHaveAttribute("open", "");
  await panel.locator("[data-repeat-technical-differences]").scrollIntoViewIfNeeded();
  for(const theme of ["dark","light"]) {
    await page.emulateMedia({colorScheme:theme}); await assertNoViewportOverflow(page,`320 repeat ${theme}`);
    const button=await panel.locator("[data-repeat-submit]").boundingBox(); expect(button.x).toBeGreaterThanOrEqual(0); expect(button.x+button.width).toBeLessThanOrEqual(320); expect(button.y+button.height).toBeLessThanOrEqual(568);
    await page.screenshot({path:info.outputPath(`generation-repeat-320-${theme}.png`),animations:"disabled"});
  }
  for(let i=0;i<12;i++){await page.keyboard.press("Tab");await expectFocusInside(page,"#generation-repeat");}
});

test("uncertain response reload only recovers original request, even from gallery",async({page})=>{
  let submitted, sends=0, recovered;
  await page.route(`**${prefix}submit`,route=>{sends++;submitted=new URLSearchParams(route.request().postData());return route.abort("failed");});
  await page.route(`**${prefix}status?*`,route=>{recovered=new URL(route.request().url()).searchParams.get("request_id");return route.fulfill({json:accepted(submitted)});});
  await open(page); await dialog(page).locator("[data-repeat-submit]").click();
  await expect(dialog(page)).toHaveAttribute("data-phase","uncertain");
  await page.goto("/preview/gallery"); await expect(dialog(page).locator("[data-repeat-task]")).toBeVisible();
  expect(sends).toBe(1); expect(recovered).toBe(submitted.get("client_request_id"));
  await page.reload(); await expect(dialog(page)).not.toBeVisible(); expect(sends).toBe(1);
});

test("404 remains uncertain and explicit discard fences the same identity",async({page})=>{
  let submitted, discarded;
  await page.route(`**${prefix}submit`,route=>{submitted=new URLSearchParams(route.request().postData());return route.abort();});
  await page.route(`**${prefix}status?*`,route=>route.fulfill({status:404,json:{error:"missing"}}));
  await page.route(`**${prefix}discard`,route=>{discarded=new URLSearchParams(route.request().postData());return route.fulfill({json:{...accepted(discarded),accepted:false,cancelled:true,job_id:undefined}});});
  await open(page); await dialog(page).locator("[data-repeat-submit]").click(); await dialog(page).locator("[data-repeat-recover]").click();
  await expect(dialog(page)).toContainText("пока не найден");
  await dialog(page).locator("[data-repeat-discard]").click(); await expect(dialog(page)).toHaveAttribute("data-phase","cancelled");
  expect(discarded.get("client_request_id")).toBe(submitted.get("client_request_id"));
  await page.reload(); await expect(dialog(page)).not.toBeVisible();
});

test("pending inspection completes without send; blocked input leaves editor route",async({page})=>{
  let checks=0;
  await page.route(`**${prefix}check`,route=>{checks++;return route.fulfill({json:checks===1?{...checkView(),state:"pending",message:"Проверяем файлы моделей...",confirmation:undefined}:checkView()});});
  await open(page); await expect(dialog(page)).toHaveAttribute("data-phase","ready"); expect(checks).toBe(2);
  await page.route(`**${prefix}check`,route=>route.fulfill({json:{...checkView(),state:"blocked",message:"Исходное изображение больше не хранится.",confirmation:undefined}}));
  await dialog(page).locator("[data-repeat-check]").click(); await expect(dialog(page)).toHaveAttribute("data-phase","blocked");
  await expect(dialog(page).locator("[data-repeat-submit]")).not.toBeVisible();
  await expect(dialog(page).locator("[data-repeat-edit]")).toHaveAttribute("href",`/generate?edit_job=${sourceID}`);
});

test("storage denial prevents submit and access rejection clears private facts",async({page})=>{
  let sends=0;
  await page.addInitScript(()=>{const original=Storage.prototype.setItem;Storage.prototype.setItem=function(k,v){if(k.startsWith("gateway.generation-repeat.pending."))throw Error("denied");return original.call(this,k,v);};});
  await page.route(`**${prefix}submit`,route=>{sends++;return route.abort();});
  await open(page); await dialog(page).locator("[data-repeat-submit]").click(); await expect(dialog(page)).toHaveAttribute("data-phase","storage_error"); expect(sends).toBe(0);
  await page.route(`**${prefix}check`,route=>route.fulfill({status:403,json:{error:"Доступ к повтору закрыт"}}));
  await page.reload();
  await page.evaluate(() => { window.AIGatewayGeneration.openRepeat = window.AIGatewayGeneration.openCheckedRepeat; });
  if(await page.locator("#studio-result-tab").isVisible())await page.locator("#studio-result-tab").click();
  await page.locator(`[data-recent-key="job:${sourceID}"]`).click();
  await page.locator(`[data-job-id="${sourceID}"]`).getByRole("button",{name:"Повторить",exact:true}).click();
  await expect(dialog(page)).toContainText("Доступ к повтору закрыт"); await expect(dialog(page).locator("[data-repeat-details]")).not.toBeVisible(); await expect(dialog(page).locator("img")).toHaveCount(0);
});

test("sensitive and expired media bytes are not requested before reveal",async({page})=>{
  let reads=0; const data=checkView(); data.source.media[0].sensitive=true; data.source.media[0].url="/preview/studio-result.jpg?repeat-sensitive=1";
  await page.route("**/preview/studio-result.jpg?repeat-sensitive=1",route=>{reads++;return route.continue();});
  await page.route(`**${prefix}check`,route=>route.fulfill({json:data}));
  await open(page); await expect(dialog(page).getByRole("button",{name:"Показать результат 18+"})).toBeVisible(); expect(reads).toBe(0);
  await dialog(page).getByRole("button",{name:"Показать результат 18+"}).click(); await expect.poll(()=>reads).toBe(1);
  data.source.media[0].expires_unix=Date.now()-1000; data.source.media[0].pinned=true;
  await dialog(page).locator("[data-repeat-check]").click(); await expect(dialog(page)).toContainText("Срок хранения результата истёк"); expect(reads).toBe(1);
});

test("gallery viewer closes its focus trap before opening checked repeat",async({page})=>{
  await page.goto("/preview/gallery");
  await page.evaluate(() => { window.AIGatewayGeneration.openRepeat = window.AIGatewayGeneration.openCheckedRepeat; });
  const trigger=page.locator("[data-gallery-open]").first(); await trigger.click();
  await page.locator("[data-gallery-lightbox-repeat]").click();
  await expect(page.locator("#gallery-lightbox")).not.toBeVisible(); await expect(dialog(page)).toHaveAttribute("data-phase","ready");
  for(let i=0;i<10;i++){await page.keyboard.press("Tab");await expectFocusInside(page,"#generation-repeat");}
  await page.keyboard.press("Escape"); await expect(trigger).toBeFocused();
});

test("native video and multiple outputs stay contained and stop when closed",async({page},info)=>{
  const data=checkView(); data.template_id="minimax-h3-video"; data.model="MiniMax H3"; data.workflow="MiniMax H3 Video";
  data.quota={video:{daily_limit:2,daily_remaining:1,total_limit:8,total_remaining:5}};
  data.source.media=[{id:902,url:"/preview/task-video.mp4",filename:"ceramic-study.mp4",media_type:"video",expires_unix:Date.now()+3600000},...data.source.media];
  await page.route(`**${prefix}check`,route=>route.fulfill({json:data}));
  await open(page); const video=dialog(page).locator("video"); await expect(video).toBeVisible();
  await expect.poll(()=>video.evaluate(v=>v.readyState)).toBeGreaterThanOrEqual(2);
  await video.evaluate(v=>{v.muted=true;return v.play();}); await expect.poll(()=>video.evaluate(v=>v.currentTime)).toBeGreaterThan(0);
  await expect(dialog(page)).toContainText("1 видео"); await expect(dialog(page)).toContainText("сегодня осталось 1 из 2");
  await page.screenshot({path:info.outputPath("generation-repeat-video.png"),animations:"disabled"});
  await dialog(page).locator("[data-repeat-next]").click(); await expect(video).toHaveCount(0); await expect(dialog(page).locator("img")).toBeVisible();
  await expect(dialog(page).locator("[data-repeat-media-count]")).toHaveText("2 / 2");
  await dialog(page).locator("[data-repeat-previous]").click(); await expect(video).toBeVisible();
  await dialog(page).locator("[data-repeat-close]").click(); await expect(dialog(page).locator("video,img")).toHaveCount(0);
});

test("expired confirmation and server drift require a fresh explicit decision",async({page})=>{
  let sends=0;
  await page.route(`**${prefix}check`,route=>route.fulfill({json:{...checkView(),expires_at:Date.now()+1200}}));
  await page.route(`**${prefix}submit`,route=>{sends++;return route.fulfill({status:409,json:{error:"Условия повтора изменились"}});});
  await open(page); await expect(dialog(page)).toHaveAttribute("data-phase","expired"); await expect(dialog(page).locator("[data-repeat-submit]")).not.toBeVisible(); expect(sends).toBe(0);
  await page.route(`**${prefix}check`,route=>route.fulfill({json:checkView()})); await dialog(page).locator("[data-repeat-check]").click(); await dialog(page).locator("[data-repeat-submit]").click();
  await expect(dialog(page)).toHaveAttribute("data-phase","uncertain"); await expect(dialog(page)).toContainText("Условия повтора изменились"); expect(sends).toBe(1);
  await dialog(page).locator("[data-repeat-check]").click(); await expect(dialog(page)).toHaveAttribute("data-phase","ready"); expect(sends).toBe(1);
});

test("closed submission can finish without a second POST on reopening",async({page})=>{
  let release; const gate=new Promise(resolve=>{release=resolve;}); let sends=0;
  await page.route(`**${prefix}submit`,async route=>{sends++; const body=new URLSearchParams(route.request().postData()); await gate; await route.fulfill({json:accepted(body)});});
  await open(page); await dialog(page).locator("[data-repeat-submit]").click(); await expect(dialog(page)).toHaveAttribute("data-phase","submitting");
  await dialog(page).locator("[data-repeat-close]").click(); await page.locator(`[data-job-id="${sourceID}"]`).getByRole("button",{name:"Повторить",exact:true}).click();
  await expect(dialog(page)).toHaveAttribute("data-phase","submitting"); expect(sends).toBe(1); release();
  await expect(dialog(page).locator("[data-repeat-task]")).toBeVisible(); expect(sends).toBe(1);
});
