const {chromium,expect}=require('@playwright/test');
const fs=require('node:fs/promises');
const path=require('node:path');

(async()=>{
 const base=process.env.AIHUB_VERIFY_BASE||'http://127.0.0.1:8090',folder=path.resolve(__dirname,'../artifacts/production-release-20261013-aihub-beta6-r1');
 if(!['http://127.0.0.1:8090','https://ai.neurodock.ru'].includes(base))throw new Error('Unsupported validation origin');
 const generate=process.env.AIHUB_VERIFY_GENERATE==='true';
 if(!process.env.GATEWAY_VERIFY_SESSION)throw new Error('Missing temporary session');
 await fs.mkdir(folder,{recursive:true});
 const browser=await chromium.launch({headless:true}),report=[];
 try{
  for(const viewport of [{width:1280,height:900},{width:390,height:844}]){
   const context=await browser.newContext({viewport});
   await context.addCookies([{name:'gateway_session',value:process.env.GATEWAY_VERIFY_SESSION,url:base}]);
   const page=await context.newPage(),errors=[];
   page.on('pageerror',e=>errors.push(e.message));
   await page.route('**/*',route=>{
    const req=route.request(),url=new URL(req.url());
    if(url.origin!==base)return route.abort();
    if(url.pathname.includes('draft')&&req.method()==='GET')return route.fulfill({status:404,contentType:'application/json',body:'{}'});
    if(!['GET','HEAD'].includes(req.method()))return route.fulfill({status:409,contentType:'application/json',body:'{"error":"verification_ui_read_only"}'});
    return route.continue();
   });
   await page.goto(base+'/generate',{waitUntil:'networkidle'});
   await page.locator('.scenario-choice').filter({hasText:'Видео'}).click();
   await page.locator('[data-preset-id="aihub-minimax-h3"]').click();
   await page.locator('[name="aihub_mode"][value="photo"]').check();
   const select=page.locator('#generation-model');
   const options=await select.locator('option').evaluateAll(nodes=>nodes.map(n=>({id:n.value,label:n.textContent,hidden:n.hidden,disabled:n.disabled,aihub:n.dataset.aihubOnly,turbo:n.dataset.videoIntegratedTurbo})));
   const turbo=options.find(n=>n.aihub==='true'&&n.turbo==='true'&&n.label.includes('beta6'));
   if(!turbo||turbo.hidden||turbo.disabled)throw new Error('Installed beta6 missing from the AIHUB model selector');
   await select.selectOption(turbo.id);
   const steps=page.locator('[name="aihub_steps"]');
   await expect(steps).toHaveValue('10');await expect(steps).toHaveAttribute('min','8');await expect(steps).toHaveAttribute('max','12');
   await select.scrollIntoViewIfNeeded();await page.screenshot({path:path.join(folder,`aihub-model-${viewport.width}.png`)});
   await page.locator('[data-preset-id="minimax-h3-video"]').click();
   const ordinary=await select.locator('option').evaluateAll(nodes=>nodes.find(n=>n.dataset.aihubOnly!=='true'&&n.textContent.includes('beta6')&&!n.disabled&&!n.hidden)?.value);
   if(!ordinary)throw new Error('Ordinary MiniMax lost beta6');
   await page.locator('[data-preset-id="aihub-minimax-h3"]').click();await select.selectOption(turbo.id);
   const csrf=await page.locator('#generation-form input[name="csrf"]').inputValue();
   const image=await fs.readFile(path.resolve(__dirname,'../artifacts/krea2-full-20261013/comfy-stage/input/gateway-krea-stage-reference.png'));
   const uploaded=await context.request.post(base+'/generate/upload/image',{multipart:{csrf,image:{name:'aihub-beta6-neutral-test.png',mimeType:'image/png',buffer:image}},headers:{Origin:base}});
   const file=await uploaded.json();if(!uploaded.ok())throw new Error('Neutral test photo upload failed');
   const body={csrf,template_id:'minimax-h3-video',generation_workflow:'aihub-minimax-h3',model:turbo.id,
    aihub_mode:'photo',aihub_task:'reference',aihub_steps:'10',aihub_audio_source:'native',aihub_mask:'none',aihub_half_resolution:'true',
    input_image:[file.subfolder,file.name].filter(Boolean).join('/'),positive_prompt:'An adult woman aged 35 in a navy jacket sits at a ceramics workbench beside a handmade cup. She gently moves one hand toward the cup. A single continuous medium shot, soft window light, calm realistic motion. No speech.',
    width:'768',height:'1408',video_quality:'720',video_aspect:'9:16',video_duration_seconds:'5',video_reference_size:'match',video_output_crf:'19',
    seed:'434343',loras_configured:'true',aihub_dlss_enabled:'false',aihub_fg_enabled:'false',video_rtx_enabled:'false'};
   for(const mode of ['photo','carousel']){
    const form={...body,aihub_mode:mode};
    if(mode==='carousel')Object.assign(form,{aihub_carousel_pipeline:'v2',aihub_carousel_source:'prompt',aihub_carousel_refiner:'flux',aihub_photo_count:'1'});
    const check=await context.request.post(base+'/generate/preflight',{form,headers:{Origin:base},timeout:120000}),result=await check.json();
    if(!check.ok()||!result.ok)throw new Error(mode+' beta6 preflight failed: '+JSON.stringify(result));
   }
   if(errors.length)throw new Error('Browser errors: '+errors.join(';'));
   const item={viewport,turbo_label:turbo.label,aihub:true,ordinary:true,default_steps:10,min_steps:8,max_steps:12,photo_preflight:true,carousel_preflight:true,errors:0};report.push(item);
   if(generate&&viewport.width===1280){
    body.client_request_id=crypto.randomUUID();
    const accepted=await context.request.post(base+'/generate/run',{form:body,headers:{Origin:base},timeout:120000}),receipt=await accepted.json();
    if(!accepted.ok()||!receipt.job_id)throw new Error('AIHUB run rejected: '+JSON.stringify(receipt));
    item.job_id=receipt.job_id;item.request_id=receipt.request_id;
    await fs.writeFile(path.join(folder,'receipt.json'),JSON.stringify({job_id:item.job_id,request_id:item.request_id}));
    process.stdout.write(JSON.stringify({job_id:item.job_id,accepted:true})+'\n');
    let status,last='',terminal=false;
    const deadline=Date.now()+30*60*1000;
    while(Date.now()<deadline){
     await new Promise(resolve=>setTimeout(resolve,5000));
     status=await(await context.request.get(base+'/generate/recover?request_id='+encodeURIComponent(item.request_id))).json();
     if(status.job_state!==last){last=status.job_state;process.stdout.write(JSON.stringify({job_id:item.job_id,state:last})+'\n');}
     if(['completed','failed','cancelled'].includes(last)){terminal=true;break;}
    }
    await fs.writeFile(path.join(folder,'live.json'),JSON.stringify(status,null,2));item.state=status?.job_state;
    if(!terminal||item.state!=='completed')throw new Error('AIHUB test did not complete: '+JSON.stringify(status));
    let details;
    for(let retry=0;retry<12;retry++){
     details=await(await context.request.get(base+'/generate/jobs/detail?job_id='+encodeURIComponent(item.job_id))).json();
     if(details.job?.media?.length)break;await new Promise(resolve=>setTimeout(resolve,2000));
    }
    const media=details.job?.media||[];if(media.length!==1||media[0].media_type!=='video')throw new Error('Missing final video');
    await fs.writeFile(path.join(folder,'outputs.json'),JSON.stringify(details,null,2));
    const video=await context.request.get(base+media[0].url);if(!video.ok())throw new Error('Final video download failed');
    await fs.writeFile(path.join(folder,'result.mp4'),await video.body());
   }
   await context.close();
  }
  await fs.writeFile(path.join(folder,base.startsWith('https:')?'verification-public.json':'verification.json'),JSON.stringify(report,null,2));process.stdout.write(JSON.stringify(report)+'\n');
 }finally{await browser.close();}
})().catch(error=>{process.stderr.write(error.stack+'\n');process.exitCode=1;});
