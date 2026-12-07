import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { createHash } from 'node:crypto';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';
import { createRequire } from 'node:module';
import { nativeDiffCore } from './patch-word-diff.mjs';
import { patchRc4Client } from './patch-ui-rc4.mjs';

const stage=process.env.HARNESS_RC4_UI_STAGE;
const artifacts=fileURLToPath(new URL('../../../artifacts/',import.meta.url));
const upstream=join(artifacts,'harness-022-rc4-candidate/node_modules');
const deployed=join(artifacts,'harness-022-rc4-audit/deployed');
const hash=path=>createHash('sha256').update(readFileSync(path)).digest('hex');
const read=path=>readFileSync(path,'utf8');
const file=name=>join(stage,'OUTPUT/@deepseek-ai','dsh-client-ui-'+name,'lib/client.js');
const check=(label,fn)=>test(label,{skip:stage?false:'requires workspace rc.4 staging output'},fn);
const jsx=(type,props)=>({type,props});
const {parseExpressionAt}=createRequire(new URL('../tools/package.json',import.meta.url))('acorn');
function nativeFn(source,name,context) {
  const start=source.indexOf('function '+name+'(');
  assert.ok(start>=0,name);
  const {end}=parseExpressionAt(source,start,{ecmaVersion:'latest'});
  return vm.runInNewContext('('+source.slice(start,end)+')',context);
}

check('payload is sparse and reconstructs the verified staged frontend from the two declared bases',()=>{
  const m=JSON.parse(read(join(stage,'overlay-manifest.json')));
  assert.deepEqual(m.managedSettingsOrigins,['https://ai.neurodock.ru']);
  const output=join(stage,'OUTPUT');
  const all=(dir)=>readdirSync(dir,{withFileTypes:true}).flatMap(e=>e.isDirectory()?all(join(dir,e.name)):join(dir,e.name));
  assert.deepEqual(all(output).map(p=>p.slice(output.length+1).replaceAll('\\','/')).sort(),Object.keys(m.files).sort());
  for(const [rel,{before,after}] of Object.entries(m.files)) {
    assert.doesNotMatch(rel,/\.\.\/|lib\/index\.js|\/presets\//);
    const base=join(rel.startsWith('@ai-gateway/')?deployed:upstream,rel);
    assert.equal(existsSync(base)?hash(base):null,before,rel);
    assert.notEqual(before,after,rel);
    assert.equal(hash(join(output,rel)),after,rel);
    assert.equal(hash(join(stage,rel)),after,rel);
  }
  const removed=Object.keys(m.remove);
  assert.equal(removed.length,1);
  assert.equal(hash(join(upstream,removed[0])),m.remove[removed[0]]);
  assert.equal(existsSync(join(stage,removed[0])),false);
  const html=read(join(output,'@deepseek-ai/dsh-web-frontend/dist/index.html'));
  const entry=html.match(/assets\/(index-gw-[0-9a-f]{16}\.js)/)?.[1];
  assert.ok(entry && m.files['@deepseek-ai/dsh-web-frontend/dist/assets/'+entry]);
  const proof=JSON.parse(read(join(output,'@ai-gateway/harness-ui/.native-ru-022-proof.json')));
  for(const [k,v] of Object.entries(proof.files))assert.equal(hash(join(output,k)),v,k);
  for(const [k,v] of Object.entries(proof.inputs))assert.equal(hash(join(stage,'@ai-gateway/harness-ui',k)),v,k);
  // Apart from the reviewed locale hint and settings layout, preserve the deployed custom client byte for byte.
  const restore=read(join(output,'@ai-gateway/harness-ui/client.js'))
    .replace('Укажите адрес с префиксом API или оставьте поле пустым для официального адреса. Провайдер добавляет {path}.','Оставьте пустым для адреса провайдера по умолчанию.')
    .replace('body[data-gateway-harness] .VOzbGW_options { min-height: 0; }','body[data-gateway-harness] .VOzbGW_content { min-height: 0; }');
  assert.ok(restore===read(join(deployed,'@ai-gateway/harness-ui/client.js')),'unexplained custom client drift');
});

check('rc.4 chat forwards native selection context, streaming and presented files',()=>{
  const s=read(file('chat')),a=s.indexOf('function AssistantMarkdown('),b=s.indexOf('});function ProcessReasoning',a);
  assert.ok(a>=0 && b>a);
  const calls=[], Component=vm.runInNewContext('('+s.slice(a,b+1)+')',{
    react:{useMemo:f=>f(),Fragment:'fragment'},react_jsx_runtime:{jsx,jsxs:jsx},
    markdownLabels:()=>({}),AssistantMarkdown_module_css_default:{},document:{baseURI:'https://fixture.invalid/'},
  });
  const files=[{path:'synthetic.png'}], mentions={};
  Component({blocks:[{kind:'text',text:'synthetic'}],streaming:true,textInteractionSource:true,presentedFiles:files,mentions,
    renderSlot:(key,value)=>calls.push([key,value]),t:k=>k});
  const [[key,props]]=calls;
  assert.equal(key,'gateway.chat.assistant-text');
  assert.equal(props.text,'synthetic'); assert.equal(props.streaming,true);assert.equal(props.textInteractionSource,true);
  assert.equal(props.presentedFiles,files);assert.equal(props.fileMentions,mentions);
});

check('rc.4 queue retains user corrections, excludes transcript duplicates and preserves IME',()=>{
  const s=read(file('conversation')),a=s.indexOf('const queue=(0,react.useMemo)(()=>{const rows='),b=s.indexOf('const rowCount=',a);
  assert.ok(a>=0&&b>a);
  const view=vm.runInNewContext('(function(inbox,pendingSubmissions){'+s.slice(a,b)+'return [queue,pendingQueue]})',
    {react:{useMemo:f=>f()},EMPTY_QUEUE:[]});
  const row=(id,kind='user')=>({id,source:{kind,rpcId:id}});
  const [queue,pending]=view({'next-turn':[row('a'),row('old')],'next-step':[row('b'),row('tool','tool')]},
    [{placement:'transcript',requestId:'old'},{placement:'steering',requestId:'b'},{placement:'steering',requestId:'c'}]);
  assert.equal(queue.map(r=>r.id).join(','),'a,b');assert.equal(pending.map(r=>r.requestId).join(','),'c');
  assert.match(s,/return event!==null&&isComposingEvent\(event,recentlyComposing\)\},4\)/);
  assert.match(s,/const primarySubmitMode="queue"/);
});

check('review and tool renderer share the rc.4 diff engine and preserve unchanged text',()=>{
  const assets=join(stage,'OUTPUT/@deepseek-ai/dsh-web-frontend/dist/assets');
  const s=read(join(assets,readdirSync(assets).find(n=>/^index-gw-.*\.js$/.test(n))));
  const {core}=nativeDiffCore(s);
  const injection=s.slice(s.indexOf('const gatewayNativeWordDiff='),s.indexOf('function rW({diffs:e,'));
  const words=vm.runInNewContext(core+';'+injection+'gatewayNativeWordDiff');
  const d=read(file('deliverables'));
  const a=d.indexOf('const gatewayReviewWordDiff='),b=d.indexOf('function DiffText',a);
  const review=vm.runInNewContext(d.slice(a,b)+'gatewayReviewWordDiff',{_deepseek_ai_dsh_client_ui_primitives:{gatewayWordDiff:words}});
  const pair=[{kind:'del',text:'The old word remains.'},{kind:'add',text:'The new word remains.'}];
  const rows=review.prepare({hunks:[{}]},()=>pair).hunks[0].gatewayWordRows;
  assert.equal(rows.map(r=>r.wordParts.filter(p=>p.changed).map(p=>p.text).join('')).join(','),'old,new');
  assert.match(read(file('tool')),/\.\.\.diffBody.card,labels:diffLabels,maxLines:300/);
  assert.match(d,/const wrap=state\?\.wrap!==false/);
});

check('files preserve native rows and accessories; only files and directories expose extra actions',()=>{
  const source=read(file('sidebar-files')), calls=[];
  const Entry=nativeFn(source,'Entry',{Name:'name',react:{Fragment:'fragment'},react_jsx_runtime:{jsx,jsxs:jsx},FileTree_module_css_default:{},
    _deepseek_ai_dsh_client_ui_primitives:{classifyFileType:()=>''},clsx:()=>''});
  const tree={expanded:new Set(),Accessory:'native',t:key=>key,input:{renderGatewayActions:(...args)=>calls.push(args)}};
  for(const kind of ['file','directory','other']) {
    const row=Entry({node:{entry:{name:'demo',path:'/synthetic/'+kind},kind},tree});
    assert.equal(row.props['data-files-entry'],kind);assert.match(JSON.stringify(row),/"type":"native"/);
  }
  assert.deepEqual(calls,[['/synthetic/file','file'],['/synthetic/directory','directory']]);
  const image={type:'synthetic image'};
  assert.equal(nativeFn(read(file('deliverables')),'PresentedFileCard',{})({generatedImage:image}),image);
});

check('upload cancellation keeps the native callback; goal editor ignores Enter and respects IME Escape',()=>{
  const source=read(file('attachment')), metrics={percent:25,speed:null,remaining:null}, clicks=[];
  const Card=nativeFn(source,'FileCard',{react:{useRef:()=>({}),useState:()=>[metrics,()=>{}],useEffect:()=>{}},
    react_jsx_runtime:{jsx,jsxs:jsx}, FileCard_module_css_default:{},uploadMetricsText:()=> 'Measuring speed',
    _deepseek_ai_dsh_client_ui_primitives:{fileExtension:()=> 'png',fileSizeText:()=>''}});
  const card=Card({name:'demo.png',bytes:100,progress:.25,state:'uploading',labels:{uploading:'Uploading'},onRemove:()=>clicks.push('cancel')});
  assert.equal(card.props['data-gateway-upload-card'],'');
  assert.match(JSON.stringify(card),/25%/);
  const cancel=card.props.children.find(node=>node?.props['aria-label']==='Cancel upload');
  cancel.props.onClick();
  const g=read(file('goal')),start=g.indexOf('("textarea",{className:"gateway-goal-editor"'),end=g.indexOf(',actionError',start);
  assert.ok(start>0&&end>start);
  const area=vm.runInNewContext('jsx'+g.slice(start,end),{jsx,t:key=>key,draft:'',setDraft:()=>{},setEditing:v=>clicks.push(v)});
  const key=(key,isComposing)=>area.props.onKeyDown({key,nativeEvent:{isComposing},preventDefault:()=>clicks.push('prevent')});
  key('Enter',false);key('Escape',true);key('Escape',false);
  assert.deepEqual(clicks,['cancel','prevent',false]);
});

check('all native CSS module selectors referenced by staged mobile styles exist in rc.4',()=>{
  const css=read(join(stage,'@ai-gateway/harness-ui/mobile.css')),root=join(stage,'@deepseek-ai');
  const selectors=[...new Set([...css.matchAll(/\.([A-Za-z0-9_]{6}_[A-Za-z0-9_]+)/g)].map(m=>m[1]))];
  const bundles=readdirSync(root).map(n=>join(root,n,'lib/client.js')).filter(existsSync).map(read).join('\n');
  assert.ok(selectors.length>30);
  assert.deepEqual(selectors.filter(s=>!bundles.includes(s)),[]);
});

check('archive action requires an archived target, permission and explicit confirmation; no live calls',async()=>{
  const s=read(file('workspace')),a=s.indexOf('const deletingChats ='),b=s.indexOf('}function usePinState',a);
  assert.ok(a>=0&&b>a);
  let create,confirm=false,requests=0;
  vm.runInNewContext(s.slice(a,b),{register:(_id,_order,_access,f)=>{create=f},archived:t=>t.archived,allowed:t=>t.allowed,
    ctx:{locale:{getSnapshot:()=>({active:'en'})}},window:{confirm:()=>confirm},URL,document:{baseURI:'https://fixture.invalid/harness/'},
    fetch:async(url,options)=>{requests++;assert.equal(url.pathname,'/harness/api/gateway-archive/delete');assert.equal(options.mode,'same-origin');assert.deepEqual(JSON.parse(options.body),{sessionId:'test',confirm:true});return {ok:true,json:async()=>({ok:true})}}});
  const t={archived:true,allowed:true,sessionId:'test'};
  assert.equal(create({...t,archived:false}).length,0);assert.equal(create({...t,allowed:false}).length,0);
  const [item]=create(t);await item.run();assert.equal(requests,0);confirm=true;await item.run();assert.equal(requests,1);
  assert.throws(()=>patchRc4Client('workspace',s),/Unexpected pristine/);
});
