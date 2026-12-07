const { chromium,expect }=require('@playwright/test');
const fs=require('node:fs/promises');
const path=require('node:path');

(async()=>{
 const base='http://127.0.0.1:8090',folder=path.resolve(__dirname,'../artifacts/production-release-20261013-krea-pro-r1');
 const generate=process.env.KREA_PRO_VERIFY_GENERATE==='true',mode=process.env.KREA_PRO_VERIFY_MODE||'text';
 const cancel=process.env.KREA_PRO_VERIFY_CANCEL==='true',references=Number(process.env.KREA_PRO_VERIFY_REFERENCES||1);
 const width=Number(process.env.KREA_PRO_VERIFY_WIDTH||640),height=Number(process.env.KREA_PRO_VERIFY_HEIGHT||832);
 if(!process.env.GATEWAY_VERIFY_SESSION)throw new Error('Missing temporary session');
 const browser=await chromium.launch({headless:true});
 const report=[];
 try{
  for(const viewport of generate?[{width:1280,height:900}]:[{width:1280,height:900},{width:390,height:844}]){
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
   await page.locator('.scenario-choice').filter({hasText:'Изображение'}).click();
   const button=page.locator('[data-preset-id="krea2-pro"]');
   await expect(button).toBeEnabled();await button.click();
   await expect(page.locator('[name="krea_pro_mode"]')).toBeVisible();
   await expect(page.locator('#generation-cfg')).toHaveValue('2');
   await page.locator('[name="krea_pro_mode"]').selectOption(mode);
   const modelID=await page.locator('#generation-model').inputValue();
   const csrf=await page.locator('#generation-form input[name="csrf"]').inputValue();
   await page.locator('[name="positive_prompt"]').fill('An adult woman aged 35 in a navy jacket at a ceramics workbench, natural skin and soft window light.');
   await page.locator('[data-studio-settings-target="processing"]').click();
   const controls=page.locator('[data-krea-pro-controls]');
   const optionCount=(await (await context.request.get(base+'/static/krea-pro-options.json')).json()).length;
   await expect(controls.locator('section')).toHaveCount(optionCount);
   await controls.locator('summary').filter({hasText:'Детализация',exact:true}).click();
   await expect(controls.locator('[data-krea-pro-toggle="4046"]')).toBeChecked();
   await controls.locator('[data-krea-pro-toggle="4013"]').check();
   const settings=await page.locator('[name="krea_pro_settings"]').inputValue();
   if(JSON.parse(settings).enabled['4013']!==true)throw new Error('Effect settings not persisted');
   const dialog=await page.locator('#studio-settings').evaluate(element=>{
    const info=node=>{const r=node.getBoundingClientRect(),s=getComputedStyle(node);return {x:r.x,y:r.y,width:r.width,height:r.height,position:s.position,top:s.top,transform:s.transform,display:s.display,scrollTop:node.scrollTop,overflow:s.overflow};};
    return {frame:info(element),heading:info(element.querySelector('header')),close:info(element.querySelector('#studio-settings-close')),viewport:{width:innerWidth,height:innerHeight}};
   });
   if(dialog.close.y<0||dialog.close.y+dialog.close.height>viewport.height)throw new Error('Dialog close button outside viewport');
   await page.waitForTimeout(350);
   if(!generate)process.stdout.write(JSON.stringify({dialog})+'\n');
   await page.screenshot({path:path.join(folder,`processing-${viewport.width}.png`)});
   if(errors.length)throw new Error('Browser errors: '+errors.join(';'));
   const body={csrf,template_id:'text-to-image',generation_workflow:'krea2-pro',model:modelID,
    positive_prompt:'An editorial photograph of an adult woman aged 35 wearing a navy cotton jacket over a white shirt, sitting at a wooden workbench in a bright ceramics studio. Both hands rest naturally beside a handmade ceramic cup. Natural skin texture, individual hair strands, fine woven fabric and subtle glaze imperfections. Soft window side light, neutral color balance, realistic proportions, uncluttered background, eye level 50mm lens.',
    negative_prompt:'blur, duplicate objects, distorted hands, watermark',width:String(width),height:String(height),aspect_ratio:'custom',output_megapixels:String(Math.min(4.27,Math.max(.5,width*height/1e6))),
    steps:'10',cfg:'2',denoise:'1',sampler:'euler',scheduler:'simple',seed:'424242',dimension_multiple:'16',max_longest_side:'0',
    loras_configured:'true',krea_ultra_step_swap:'6',krea_ultra_low_cfg:'1',krea_ultra_detail_amount:'0.34',krea_ultra_speed_boost:'false',krea_ultra_grow_step:'4',
    krea_pro_mode:mode,krea_pro_upscale:'2',krea_pro_match_source:'false',krea_pro_settings:process.env.KREA_PRO_VERIFY_SETTINGS||'{}'};
   if(mode!=='text'){
    const reference=await fs.readFile(path.resolve(__dirname,'../artifacts/krea2-full-20261013/comfy-stage/input/gateway-krea-stage-reference.png'));
    const upload=await context.request.post(base+'/generate/upload/image',{multipart:{csrf,image:{name:'krea-pro-neutral-reference.png',mimeType:'image/png',buffer:reference}},headers:{Origin:base}});
    const input=await upload.json();if(!upload.ok())throw new Error('Neutral reference upload failed: '+JSON.stringify(input));
    body.input_image=[input.subfolder,input.name].filter(Boolean).join('/');
    if(['references','identity','control'].includes(mode)){
     for(let i=2;i<=references;i++){
      const uploaded=await context.request.post(base+'/generate/upload/image',{multipart:{csrf,image:{name:`krea-pro-neutral-reference-${i}.png`,mimeType:'image/png',buffer:reference}},headers:{Origin:base}});
      const file=await uploaded.json();if(!uploaded.ok())throw new Error('Additional neutral reference upload failed');
      body['input_image_'+i]=[file.subfolder,file.name].filter(Boolean).join('/');
     }
    }
    if(mode==='inpaint'){
     const buffer=Buffer.from(await page.evaluate(()=>{const canvas=document.createElement('canvas');canvas.width=640;canvas.height=832;const ctx=canvas.getContext('2d');ctx.fillStyle='black';ctx.fillRect(0,0,640,832);ctx.fillStyle='white';ctx.fillRect(120,350,400,360);return canvas.toDataURL('image/png').split(',')[1];}),'base64');
     const maskUpload=await context.request.post(base+'/generate/upload/image',{multipart:{csrf,image:{name:'krea-pro-test-mask.png',mimeType:'image/png',buffer}},headers:{Origin:base}});
     const mask=await maskUpload.json();if(!maskUpload.ok())throw new Error('Mask upload failed');body.input_image_2=[mask.subfolder,mask.name].filter(Boolean).join('/');
     body.positive_prompt="Change the woman's jacket to a forest green cotton jacket. Keep her face, pose, room and lighting unchanged.";
    }
   }
   const check=await context.request.post(base+'/generate/preflight',{form:body,headers:{Origin:base},timeout:120000}),preflight=await check.json();
   if(!check.ok()||!preflight.ok)throw new Error('Full preflight failed: '+JSON.stringify(preflight));
   const item={viewport,mode,references,width,height,ui:true,preflight:true,controls:optionCount,errors:errors.length,generation_submitted:false};
   report.push(item);
   if(generate){
    body.client_request_id=crypto.randomUUID();
    const accepted=await context.request.post(base+'/generate/run',{form:body,headers:{Origin:base},timeout:120000});
    const receipt=await accepted.json();if(!accepted.ok()||!receipt.job_id)throw new Error('Gateway did not accept full generation: '+JSON.stringify(receipt));
    item.job_id=receipt.job_id;item.request_id=receipt.request_id;item.generation_submitted=true;
    process.stdout.write(JSON.stringify({job_id:item.job_id,mode,accepted:true})+'\n');
    const deadline=Date.now()+45*60*1000;
    let terminal=false,status,cancellationSent=false;
    while(Date.now()<deadline){await new Promise(resolve=>setTimeout(resolve,5000));
     const response=await context.request.get(base+'/generate/recover?request_id='+encodeURIComponent(receipt.request_id));
     status=await response.json();if(['completed','failed','cancelled'].includes(status.job_state)){terminal=true;break;}
     if(cancel&&!cancellationSent&&status.job_state==='running'){
      const stopped=await context.request.post(base+'/generate/jobs/cancel',{form:{csrf,job_id:item.job_id},headers:{Origin:base},timeout:120000});
      if(!stopped.ok())throw new Error('Cancellation failed');cancellationSent=true;
     }
    }
    item.state=status?.job_state;await fs.writeFile(path.join(folder,`live-${item.request_id}.json`),JSON.stringify(status,null,2));
    if(!terminal||status.job_state!==(cancel?'cancelled':'completed'))throw new Error('Full generation did not reach expected terminal state: '+JSON.stringify({job_id:item.job_id,state:status?.job_state,message:status?.message}));
    let details;
    for(let retry=0;retry<12;retry++){
      details=await (await context.request.get(base+'/generate/jobs/detail?job_id='+encodeURIComponent(item.job_id))).json();
      if(details.job?.media?.length)break;await new Promise(resolve=>setTimeout(resolve,2000));
    }
    await fs.writeFile(path.join(folder,`outputs-${item.job_id}.json`),JSON.stringify(details,null,2));
    const outputs=details.job?.media||[];
    if(!cancel&&outputs.length!==1)throw new Error('Expected exactly one final image');
    for(let i=0;i<outputs.length;i++){
     const response=await context.request.get(base+outputs[i].url);if(!response.ok())throw new Error('Final image download failed');
     const pixels=await response.body();await fs.writeFile(path.join(folder,`result-${mode}-${item.job_id}-${i}.png`),pixels);
     if(pixels.toString('hex',0,8)!=='89504e470d0a1a0a')throw new Error('Expected a PNG final image');
     item.output_width=pixels.readUInt32BE(16);item.output_height=pixels.readUInt32BE(20);
     const settings=JSON.parse(body.krea_pro_settings),scale=settings.enabled?.['4046']===false?1:2;
     if(mode!=='outpaint'&&!settings.enabled?.['3623']&&(item.output_width!==width*scale||item.output_height!==height*scale))throw new Error('Final canvas differs from requested size');
    }
    process.stdout.write(JSON.stringify({job_id:item.job_id,state:item.state,mode})+'\n');
   }
   await context.close();
  }
  await fs.writeFile(path.join(folder,`verification-${mode}${references>1?'-'+references:''}${cancel?'-cancel':''}.json`),JSON.stringify(report,null,2));
  process.stdout.write(JSON.stringify(report)+'\n');
 }finally{await browser.close();}
})().catch(error=>{process.stderr.write(error.stack+'\n');process.exitCode=1;});
