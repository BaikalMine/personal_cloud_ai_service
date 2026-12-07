const fs = require('node:fs/promises');
const path = require('node:path');
const { createHash } = require('node:crypto');
const { chromium } = require('@playwright/test');

function widget(doc, id, name, value) {
  const node = doc.nodes.find(item => item.id === id);
  if (!node) throw new Error(`Missing source node ${id}`);
  const keys = Object.keys(node.widgets_values_named || {});
  const index = keys.indexOf(name);
  if (index >= 0) {
    node.widgets_values_named[name] = value;
    node.widgets_values[index] = value;
  } else if (name === 'value' && node.type === 'PrimitiveBoolean') {
    node.widgets_values[0] = value;
  } else throw new Error(`Unmapped widget ${id}.${name}`);
}

function adapt(doc, mode, full = false, photoCount = mode === 'references' ? 4 : 1) {
  if (doc.nodes.some(n => n.id === 4150 && n.type === 'LCRelayVSRUpscale')) return adaptV29(doc, mode, full, photoCount);
  const copy = structuredClone(doc);
  const named = id => copy.nodes.find(node => node.id === id);
  widget(copy, 3857, 'model_file', 'Krea2\\krea2TurboFP8_krea2TURBO.safetensors');
  widget(copy, 3857, 'text_encoder', 'qwen3vl_4b_bf16.safetensors');
  widget(copy, 3857, 'vae', 'krea2RealVae_v10.safetensors');
  widget(copy, 3666, 'model_name', '1xSkinContrast-SuperUltraCompact.pth');
  widget(copy, 3527, 'lora_name', 'krea2_identity_edit_v1_2.safetensors');
  widget(copy, 3517, 'lora_name', 'Krea2\\Utilities\\depth-control-lora.safetensors');
  widget(copy, 3878, 'lora', 'Krea2\\Utilities\\krea2_anypaint_rank32.safetensors');
  widget(copy, 2909, 'positive', 'An adult woman aged 35 wearing a navy jacket in a bright ceramics studio, natural proportions, realistic photography.');
  widget(copy, 3760, 'lora_rows', '[]');
  widget(copy, 3571, 'state', false);
  for (const id of [3608, 3618, 3610]) named(id).mode = 2;
  const photo = mode !== 'text';
  const reference = ['reference','references'].includes(mode);
  widget(copy, 3485, 'value', photo);
  widget(copy, 3503, 'value', photo);
  widget(copy, 3521, 'value', mode === 'identity');
  widget(copy, 3482, 'boolean', photo);
  widget(copy, 3481, 'aspect_ratio', 'custom');
  widget(copy, 3481, 'custom_width', 880);
  widget(copy, 3481, 'custom_height', 1168);
  widget(copy, 3481, 'max_resolution', 0);
  named(3489).mode = photo ? 0 : 2;
  widget(copy, 3489, 'image', 'gateway-krea-stage-reference.png');
  for (const [index, [flag, image]] of [[3532, 3535], [3554, 3556], [3567, 3566]].entries()) {
    const enabled = (mode === 'references' || full && ['identity','control'].includes(mode)) && index + 2 <= photoCount;
    widget(copy, flag, 'value', enabled);
    const target = named(image);
    if (!target || target.type !== 'LoadImage') throw new Error(`Reference node map changed: ${image}`);
    target.mode = enabled ? 0 : 2;
    widget(copy, image, 'image', 'gateway-krea-stage-reference.png');
  }
  const groups = mode === 'control' ? [423] : mode === 'lighting' ? [442] :
    mode === 'detailers' ? [466, 468] : ['inpaint', 'outpaint'].includes(mode) ? [461] : [];
  if (full) groups.push(442, 466, 468);
  for (const id of groups) {
    const group = copy.groups.find(item => item.id === id);
    if (!group) throw new Error(`Missing source group ${id}`);
    const [x, y, width, height] = group.bounding;
    for (const node of copy.nodes) {
      if (node.pos[0] >= x && node.pos[0] < x + width && node.pos[1] >= y && node.pos[1] < y + height) node.mode = 0;
    }
  }
  if (['inpaint', 'outpaint'].includes(mode)) {
    widget(copy, 3914, 'value', mode === 'inpaint');
    widget(copy, 3869, 'block', false);
    widget(copy, 3870, 'block', false);
    widget(copy, 3870, 'left', 10);
    widget(copy, 3870, 'right', 10);
  }
  if (full) {
    // Restore the encoder and reference panels, not just the image loaders.
    for (const id of [3496,3540]) {
      widget(copy,id,'Enable 1',!reference);
      widget(copy,id,'Enable 2',reference);
    }
    named(3537).mode = reference ? 4 : 0;
    named(3538).mode = reference ? 0 : 4;
    for (const id of [3513,3539,3527,3510,3514]) named(id).mode = mode==='identity' ? 0 : 4;
    for (const id of [3511,3512]) named(id).mode = mode==='identity' && photoCount>1 ? 0 : 4;
    for (const key of Object.keys(named(3515).widgets_values_named)) widget(copy,3515,key,mode==='identity');
    widget(copy,3506,'Enable 1',mode==='control');
    named(3506).properties.lcBindings['id:423'].value=mode==='control';
    for (const [index,id] of [3542,3558,3562].entries()) {
      const enabled=reference && index+2<=photoCount || mode==='identity' && index===0 && photoCount>1;
      widget(copy,id,'Enable 1',enabled);widget(copy,id,'Enable 2',enabled);widget(copy,id,'Enable 3',enabled);
      named([3681,3682,3683][index]).mode=enabled?0:4;
    }
    widget(copy,3516,'Enable 3',photo); named(3680).mode=photo?0:4;
    // The source's fourth preview was not connected to the four-image encoder.
    if(reference && photoCount===4){
      const input=named(3538).inputs.find(item=>item.name==='image4');
      if(input.link===null){
        const id=Math.max(...copy.links.map(edge=>edge[0]))+1;
        input.link=id;copy.links.push([id,3564,0,3538,named(3538).inputs.indexOf(input),'IMAGE']);
        named(3564).outputs[0].links.push(id);copy.last_link_id=id;
      }
    }
    named(4060).mode = 0;
    for (const id of [3833, 3834]) {
      named(id).widgets_values = named(id).widgets_values.map(() => true);
      named(id).widgets_values_named = Object.fromEntries(Object.keys(named(id).widgets_values_named || {}).map(key => [key, true]));
    }
    for (const node of copy.nodes) {
      for (const id of [442,466,468]) {
        if (node.properties?.lcBindings?.[`id:${id}`]) node.properties.lcBindings[`id:${id}`].value = true;
      }
    }
    named(3620).mode = 0;
    widget(copy, 3620, 'image', 'gateway-krea-stage-reference.png');
    for (const id of [3621,3622,3623,3624,3629,3631,3632,3634,3636,3641,3642,3643,3645,3646,3657,3658,3659,3773,3774,3800,3801,3832,3839,3995]) {
      const node = named(id);
      if (!node) throw new Error(`Missing optional effect ${id}`);
      node.mode = 0;
    }
    widget(copy, 4047, 'value', '2x');
    const input = named(4071).inputs.find(item => item.name === 'images');
    const edge = copy.links.find(item => item[0] === input.link);
    if (!edge) throw new Error('Final image link changed');
    const old = named(edge[1]).outputs[edge[2]];
    old.links = (old.links || []).filter(id => id !== edge[0]);
    edge[1] = 3621; edge[2] = 0;
    named(3621).outputs[0].links = [...new Set([...(named(3621).outputs[0].links || []), edge[0]])];
  }
  return copy;
}

function adaptV29(doc, mode, full, count) {
  const copy=structuredClone(doc), named=id=>copy.nodes.find(n=>n.id===id);
  const set=(id,key,value)=>widget(copy,id,key,value);
  const panel=(id,values)=>{const rows=JSON.parse(named(id).widgets_values_named.rows);for(const [index,value] of Object.entries(values))rows[Number(index)].value=value;set(id,'rows',JSON.stringify(rows));};
  set(3857,'model_file','Krea2\\krea2TurboFP8_krea2TURBO.safetensors');
  set(3857,'text_encoder','qwen3vl_4b_bf16.safetensors');set(3857,'vae','krea2RealVae_v10.safetensors');
  set(3760,'lora_rows','[]');set(4020,'lora_rows','[]');set(4080,'state',false);
  for(const id of [3608,3618,3610])if(named(id))named(id).mode=2;
  const photo=mode!=='text', reference=['reference','references'].includes(mode);
  panel(4109,{0:photo,1:false,2:false,4:photo});
  for(const [index,id] of [4106,4107,4108].entries())panel(id,{0:photo&&index+2<=count,1:false});
  set(3521,'value',mode==='identity');
  set(3481,'aspect_ratio','custom');set(3481,'custom_width',880);set(3481,'custom_height',1168);set(3481,'max_resolution',0);
  for(const [i,id] of [3489,3535,3556,3566].entries()){named(id).mode=photo&&i<count?0:2;set(id,'image','gateway-krea-stage-reference.png');}
  for(const id of [3496,3540]){set(id,'Enable 1',!reference);set(id,'Enable 2',reference);}
  named(3537).mode=reference?4:0;named(3538).mode=reference?0:4;
  for(const id of [3513,3539,3527,3510,3514])named(id).mode=mode==='identity'?0:4;
  for(const id of [3511,3512])named(id).mode=mode==='identity'&&count>1?0:4;
  for(const key of Object.keys(named(3515).widgets_values_named))set(3515,key,mode==='identity');
  set(3506,'Enable 1',mode==='control');
  if(named(3506).properties.lcBindings?.['id:423'])named(3506).properties.lcBindings['id:423'].value=mode==='control';
  for(const [i,id] of [3542,3558,3562].entries()){
    const enabled=reference&&i+2<=count||mode==='identity'&&i===0&&count>1;
    for(const key of Object.keys(named(id).widgets_values_named))set(id,key,enabled);
    named([3681,3682,3683][i]).mode=enabled?0:4;
  }
  set(3516,'Enable 3',photo);named(3680).mode=photo?0:4;
  set(3527,'lora_name','krea2_general_edit_v2.safetensors');
  set(3517,'lora_name','Krea2\\Utilities\\depth-control-lora.safetensors');
  set(3878,'lora','Krea2\\Utilities\\krea2_anypaint_rank32.safetensors');
  if(reference&&count===4){const n=named(3538),input=n.inputs.find(x=>x.name==='image4');if(input.link==null){const id=Math.max(...copy.links.map(x=>x[0]))+1;input.link=id;copy.links.push([id,3564,0,n.id,n.inputs.indexOf(input),'IMAGE']);named(3564).outputs[0].links.push(id);}}
  const groups=[...(full?[442,466,468]:[]),...(mode==='control'?[423]:[]),...(['inpaint','outpaint'].includes(mode)?[461]:[])];
  for(const id of groups){const group=copy.groups.find(g=>g.id===id);if(!group)throw Error('Missing group '+id);const[x,y,w,h]=group.bounding;for(const n of copy.nodes)if(n.pos[0]>=x&&n.pos[0]<x+w&&n.pos[1]>=y&&n.pos[1]<y+h)n.mode=0;}
  if(['inpaint','outpaint'].includes(mode)){set(3914,'value',mode==='inpaint');set(4089,'block',false);set(4089,'selections','[]');set(3870,'block',false);set(3870,'left',10);set(3870,'right',10);}
  for(const id of [3621,3622,3623,3624,3629,3631,3632,3634,3636,3641,3642,3643,3645,3646,3659,3773,3774,3800,3801,3832,3995,4096,4150])named(id).mode=full?0:named(id).mode;
  named(3620).mode=0;set(3620,'image','gateway-krea-stage-reference.png');
  set(4065,'Constant','Relay Image');
  return copy;
}

function finalGraph(original, full = false, mode = 'author') {
  const graph = structuredClone(original);
  const v29=Boolean(graph['4150']);
  // Do not reuse the author's cached caption or load a second LLM implicitly.
  graph[v29?'4105':'1302'].inputs = { text: 'A neutral ceramic vase on an oak table in a bright studio, realistic photography, natural surface texture.' };
  if(v29){graph['4114'].inputs.text='';graph['4114'].inputs.last_in='';graph['4114'].inputs.weights='[]';graph['4114'].inputs.block='never';}
  if(v29 && mode!=='author'){
    // LiteGraph bypasses these encoders through their first (CLIP) input.
    // An ANY switch cannot detect that it is no longer conditioning.
    const encoder=mode==='identity'?'3539':['reference','references'].includes(mode)?'3538':'3537';
    if(!graph[encoder])throw Error('Missing selected conditioning encoder '+encoder);
    graph['3541'].inputs={inputcount:2,any_01:[encoder,0]};
  }
  if(graph['3666'])graph['3666'].inputs.model_name = '1xSkinContrast-SuperUltraCompact.pth';
  graph['3662'].inputs.segformer_model = '\u2b07 Download: segformer_b2_clothes (license: other, verify before commercial use)';
  graph['3662'].inputs.vitmatte_model = '\u2b07 Download: vitmatte-small-composition-1k (Apache-2.0)';
  for (const node of Object.values(graph)) {
    if (node.class_type === 'LCSmartInpaintPipe') node.inputs.sam3_model = '\u2b07 Download: sam3.1_multiplex_fp16.safetensors (SAM 3.1, SAM License, hosted by Comfy-Org)';
    if (node.class_type === 'LCRemBG') {
      node.inputs.model = '\u2b07 Download: BiRefNet general (MIT)';
      node.inputs.vitmatte_model = '\u2b07 Download: vitmatte-small-composition-1k (Apache-2.0)';
    }
  }
  const kept = {};
  if (full) graph['4071'].inputs.images = [v29?'4150':'3621', 0];
  const visit = id => {
    if (kept[id]) return;
    const node = graph[id];
    if (!node) throw new Error(`Dangling API link ${id}`);
    kept[id] = structuredClone(node);
    for (const value of Object.values(node.inputs)) {
      if (Array.isArray(value) && value.length === 2 && typeof value[0] === 'string' && Number.isInteger(value[1])) visit(value[0]);
    }
  };
  visit('4071');
  kept['4071'].inputs.filename = 'AI-Gateway-Krea2-Pro-Stage';
  kept['4071'].inputs.path = 'krea-pro-stage';
  kept['4071'].inputs.hash_resources = false;
  if (full) {
    // Local-only labels. The service loader refuses missing assets before admission.
    kept['3857'].class_type = 'GatewayKreaProOptimizer';
    kept['3857'].inputs.assets = 'ready';
    kept['3662'].inputs.segformer_model = 'models/segformer_b2_clothes (local)';
    kept['3662'].inputs.vitmatte_model = 'models/vitmatte (local)';
    if (kept['3670']) kept['3670'].inputs.model = 'scannet.pt (BAE normals, ScanNet-trained; license unclear, verify before commercial use)';
    for (const node of Object.values(kept)) {
      if (node.class_type === 'LCSmartInpaintPipe') node.inputs.sam3_model = 'sam3.1_multiplex_fp16.safetensors (SAM 3.1, SAM License)';
      if (node.class_type === 'LCRemBG') {
        node.inputs.model = 'BiRefNet general (MIT)';
        node.inputs.vitmatte_model = 'models/vitmatte (local)';
      }
    }
  }
  return kept;
}

async function main() {
  const root = path.resolve(__dirname, '..');
  const v29=process.argv.includes('--v29');
  const out = path.join(root, v29?'artifacts/krea2-v29-20261110':'artifacts/krea2-full-20261013');
  const raw = await fs.readFile(path.join(root,
    v29?'integrations/harness-ultra/reference/Lonecat-v29.0.1.workflow.json':'artifacts/krea2-quality-research-20261013/lonecat-v26-3-0.json'));
  if (createHash('sha256').update(raw).digest('hex') !==
      (v29?'67b3073bbb07d679d9da9002bc6d5cbaffeab13fc1b433feacb15a2e1ab8589c':'3ffa2d3c752892f95b2b586bccdf9fa8dd6ffe16d7a0809d7991bd075512c018')) {
    throw new Error('Author workflow fingerprint changed');
  }
  const workflow = JSON.parse(raw.toString('utf8'));
  const browser = await chromium.launch({ headless: true });
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
  const errors = [];
  const supported = ['text', 'reference', 'identity', 'references', 'control', 'inpaint', 'outpaint', 'lighting', 'detailers'];
  const modeIndex = process.argv.indexOf('--mode');
  const selected = modeIndex >= 0 ? process.argv[modeIndex + 1] : undefined;
  if (selected && !supported.includes(selected)) throw new Error('Unknown staging mode');
  const full = process.argv.includes('--full');
  const variants = (selected ? [selected] : process.argv.includes('--variants') ? supported : ['author']).map(mode=>({mode,count:mode==='references'?4:1}));
  if(full && process.argv.includes('--matrix')) for(const mode of ['references','identity','control']) for(const count of [2,3,4]){
    if(mode==='references' && count===4) continue;
    variants.push({mode,count,suffix:`-${count}`});
  }
  page.on('pageerror', error => errors.push(error.message));
  // Loading and exporting only. Neither generation nor external API calls are allowed.
  await page.route('**/*', route => {
    const url = new URL(route.request().url());
    if (url.origin !== 'http://127.0.0.1:18188' ||
        (url.pathname === '/prompt' && route.request().method() === 'POST')) {
      return route.abort();
    }
    return route.continue();
  });
  try {
    await page.goto('http://127.0.0.1:18188', { waitUntil: 'domcontentloaded', timeout: 60000 });
    await page.waitForFunction(() => window.comfyAPI?.app?.app?.graph, { timeout: 60000 });
    await page.waitForFunction(() => window.LiteGraph?.registered_node_types?.CFGGuider &&
      window.LiteGraph.registered_node_types.SetNode, { timeout: 60000 });
    for (const variant of variants) {
    const {mode,count,suffix=''} = variant;
    const source = mode === 'author' ? workflow : adapt(workflow, mode, full,count);
    const stem = (full ? 'full-' : '') + mode + suffix;
    if (mode !== 'author') await fs.writeFile(path.join(out, `${stem}.workflow.json`), JSON.stringify(source));
    const report = await page.evaluate(async doc => {
      const app = window.comfyAPI.app.app;
      await app.loadGraphData(doc);
      const loaded = app.graph._nodes;
      // UI bypass panels restore their own saved toggle values during loading.
      // The export scenario, rather than those stale UI toggles, owns branch modes.
      const modes = new Map(doc.nodes.map(node => [String(node.id), node.mode]));
      for (const node of loaded) node.mode = modes.get(String(node.id));
      const missing = loaded.filter(node => node.has_errors).map(node => ({ id: node.id, type: node.type }));
      let exported;
      let exportError;
      try { exported = await app.graphToPrompt(); }
      catch (error) { exportError = String(error.stack || error); }
      return {
        node_count: loaded.length, missing, export_error: exportError,
        exported,
        loaded_widgets: loaded.map(node => ({ id: node.id, type: node.type, mode: node.mode,
          widgets: (node.widgets || []).map(widget => ({ name: widget.name, value: widget.value })) })),
      };
    }, source);
    await fs.writeFile(path.join(out, `${stem}.raw-export.json`), JSON.stringify(report));
    let validation;
    if (report.exported?.output && mode !== 'author') {
      const graph = finalGraph(report.exported.output, full, mode);
      await fs.writeFile(path.join(out, `${stem}.api.json`), JSON.stringify(graph, null, 2));
      const response = await page.request.post('http://127.0.0.1:18188/gateway-krea-stage/validate', { data: { prompt: graph } });
      validation = await response.json();
    }
    await fs.writeFile(path.join(out, mode === 'author' ? 'frontend-export.json' : `${stem}.export.json`), JSON.stringify({ ...report, validation, browser_errors: errors }, null, 2));
    console.log(JSON.stringify({ mode, nodes: report.node_count, missing_count: report.missing.length,
      missing: report.missing.slice(0, 12),
      export_error: report.export_error, api_nodes: Object.keys(report.exported?.output || {}).length,
      valid: validation?.valid, final_output_valid: validation?.outputs?.includes('4071'),
      node_errors: Object.fromEntries(Object.entries(validation?.node_errors || {}).map(([id, value]) =>
        [id, value.errors.map(error => `${error.type}: ${error.details}`)])),
      browser_errors: errors.slice(0, 8) }, null, 2));
    if (report.node_count !== (v29?334:332) || report.export_error ||
        (mode !== 'author' && (!validation?.valid || !validation.outputs.includes('4071')))) process.exitCode = 1;
    }
  } finally {
    await browser.close();
  }
}

main().catch(error => { console.error(error); process.exitCode = 1; });
