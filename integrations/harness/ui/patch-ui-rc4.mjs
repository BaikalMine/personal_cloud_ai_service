import { createHash } from 'node:crypto';
import { Script } from 'node:vm';
import { generatedImageTest } from './generated-image-path.mjs';
import { createUploadMeter, uploadMetricsText } from './upload-meter.mjs';
import { archiveDeleteMenu } from './patch-archive-delete.mjs';
import { createReviewWordDiff } from './patch-word-review.mjs';
import { createWordDiff } from './word-diff.mjs';
import { nativeDiffCore } from './patch-word-diff.mjs';

// These are the unmodified published client assets, before locale reconciliation.
export const rc4Inputs = {
  chat: 'eef53e82b8cd584d2f0e543a4a93395f9d90df3bba1218891bd99d07d788de5c',
  conversation: '3d166eab312749bf8c528dd7d26d95340df75a27fec668b3510e4558fe9b343b',
  attachment: '46f607da98754a7284b4cb6ed5a0ef47a2b412976392a5d8701efcc551d3e06a',
  tool: 'f3de614452e676d2afde6c8e5305f17e1f8784f672c3208a5366c8bf132d667b',
  goal: '32a9a830e7e2d6e601816b2d38163f9e6573f4a0607f97781979461e2b8f303d',
  deliverables: 'aa7a30171ad0ba3b5c49df3d42e9bf6e5530a3b94c96d7a3c269dbc3278919c9',
  'sidebar-files': 'b33da4c36cfe673e4eb83b330da538a9d336c6189d9b1ce06364d739ebdfd453',
  workspace: '3ff4116dc91b7dc5cc57e7672e0d7935f992b339be3444a7a72992df218765ba',
  'settings-account': 'd6784ca84b593dc6207c27ae68674fd372d0545545943ed8c629d29fc524bfac',
  web: '65411dabad4de33466b12643cf30376d3d41ea1b7ce10ce329e97c89992d308b',
};

export function patchRc4Client(name, input) {
  if (createHash('sha256').update(input).digest('hex') !== rc4Inputs[name]) throw new Error('Unexpected pristine rc.4 bundle: '+name);
  return transformClient(name, input);
}

// Probe other versions without exposing unverified transformed bundles to the build.
export function probeRc4ClientAnchors(name, input) {
  if (!Object.hasOwn(rc4Inputs, name)) throw new Error('Unknown client bundle');
  transformClient(name, input);
}

export function transformAlpha3Client(name, input) {
  if (!Object.hasOwn(rc4Inputs, name) || name === 'web') throw new Error('Unknown alpha3 client bundle');
  return transformClient(name, input, true);
}

function transformClient(name, input, alpha3 = false) {
  let source = input;
  const nativePrimitives = '_deepseek_ai_dsh_client_ui_primitives' + (alpha3 ? '_client' : '');
  function edit(from, to, count = 1) {
    if (source.split(from).length !== count + 1) throw new Error(name+' anchor: '+from);
    source = source.replaceAll(from, () => to);
  }
  if (name === 'chat') {
    edit('mentions,renderSlot,useGroupAction,t})','mentions,renderSlot,useGroupAction,presentedFiles,t})');
    edit('(' + nativePrimitives + '.MarkdownText,{text:block.text,streaming,labels,fileMentions:mentions,pathImages,textInteractionSource},i)',
      '(react.Fragment,{children:renderSlot("gateway.chat.assistant-text",{text:block.text,streaming,labels,fileMentions:mentions,pathImages,textInteractionSource,presentedFiles})},i)');
    edit('const tail=useTurnData(`turn-tail`);','const tail=useTurnData(`turn-tail`);const presentedFiles=useTurnData("deliverables")?.presented??[];');
    edit('renderSlot,revealProcess,mentions,t})','renderSlot,revealProcess,mentions,presentedFiles,t})');
    edit('children:{"conversation.chat.reasoning.body":','children:{"gateway.chat.assistant-text":{kind:"single",scope:"session"},"conversation.chat.reasoning.body":');
    edit('const{expanded,toggle}=useDisclosure();','const{expanded,toggle,setExpanded}=useDisclosure();const touched=react.useRef(false),live=usePresentation(p=>!p.foldCompletedTurns);react.useEffect(()=>{if(running&&live&&!touched.current)setExpanded(true)},[running,live,setExpanded]);');
    edit('expandOnRowClick:true,onToggle:toggle,collapsedContent','expandOnRowClick:true,onToggle:()=>{touched.current=true;toggle()},collapsedContent');
  } else if (name === 'conversation') {
    edit('resolveSubmitMode(busyEnter,running,`enter`,steeringAvailable);const plainMessageDraft','"queue";const plainMessageDraft');
    edit('const rows=inbox?.[`next-turn`]??EMPTY_QUEUE;', 'const rows=[...(inbox?.["next-turn"]??EMPTY_QUEUE),...(inbox?.["next-step"]??EMPTY_QUEUE).filter(row=>row.source?.kind==="user")];');
    edit('submission.placement===`queued`&&!admitted.has','(submission.placement==="queued"||submission.placement==="steering")&&!admitted.has');
    edit('disabled:busy!==null||!running,onClick:()=>{applyAction(row.id,{kind:`steer`}', 'disabled:busy!==null||!running||(inbox?.["next-step"]??EMPTY_QUEUE).some(item=>item.id===row.id),onClick:()=>{applyAction(row.id,{kind:`steer`}');
    edit('"data-queue-dock":``,','"data-queue-dock":"","aria-label":"Очередь сообщений и корректировок",');
    if (alpha3) {
      edit('setVisibleViewLimit(Math.max(1,Math.floor((Math.round(size.inlineSize)-48)/120)))',
        'setVisibleViewLimit(Math.max(1,size.inlineSize<480?Math.min(3,Math.floor((Math.round(size.inlineSize)-48)/72)):Math.floor((Math.round(size.inlineSize)-48)/120)))');
    } else {
      edit('Math.max(1,Math.floor((row.clientWidth-48)/120))','Math.max(1,row.clientWidth<480?Math.min(3,Math.floor((row.clientWidth-48)/72)):Math.floor((row.clientWidth-48)/120))');
    }
    edit('if(event!==null&&(event.altKey||event.getModifierState(`AltGraph`)||event.ctrlKey&&event.metaKey||event.shiftKey&&(event.ctrlKey||event.metaKey)))return true;if(event?.shiftKey===true)return false;if(event!==null&&isComposingEvent(event,recentlyComposing))return true;if(handlers.arbitrate(`enter`,false)!==`pass`){event?.preventDefault();return true}event?.preventDefault();if(event?.repeat===true)return true;if(!handlers.canSubmit())return true;handlers.submit(event?.ctrlKey===true||event?.metaKey===true);return true',
      'return event!==null&&isComposingEvent(event,recentlyComposing)');
  } else if (name === 'tool') {
    edit('...diffBody.card,labels:diffLabels,maxLines:9,','...diffBody.card,labels:diffLabels,maxLines:300,');
  } else if (name === 'goal') {
    edit('(' + nativePrimitives + '.InlineEditor,{value:draft,label:t(`objective.aria`),onChange:setDraft,onSave:()=>{handleEdit()},onCancel:()=>{setEditing(false)}})',
      '("textarea",{className:"gateway-goal-editor",value:draft,"aria-label":t("objective.aria"),autoFocus:true,onChange:e=>setDraft(e.target.value),onKeyDown:e=>{if(e.key==="Escape"&&!e.nativeEvent.isComposing){e.preventDefault();setEditing(false)}}})');
  } else if (name === 'attachment') {
    const signature = 'function FileCard({name,bytes,state,progress,labels,onRemove,onRetry}){';
    edit(signature, [createUploadMeter,uploadMetricsText].join('\n')+'\n'+signature+
      'const latest=react.useRef();latest.current={progress,bytes};const [metrics,setMetrics]=react.useState(null),russian=/[А-Яа-я]/.test(labels.uploading);react.useEffect(()=>{if(state!=="uploading"){setMetrics(null);return}const meter=createUploadMeter(),publish=()=>{const {bytes,progress}=latest.current;setMetrics(meter.sample((progress??0)*bytes,bytes))};publish();const timer=setInterval(publish,500);return()=>clearInterval(timer)},[state,name,bytes]);');
    edit('const meta=state===`uploading`?labels.uploading:', 'const meta=state==="uploading"&&metrics?labels.uploading+" · "+metrics.percent+"%\\n"+uploadMetricsText(metrics,russian):state===`uploading`?labels.uploading:');
    edit('className:`${FileCard_module_css_default.card}', '"data-gateway-upload-card":state==="uploading"?"":void 0,className:`${FileCard_module_css_default.card}');
    edit('"aria-label":labels.remove,onClick:onRemove','"aria-label":state==="uploading"?(russian?"Отменить загрузку":"Cancel upload"):labels.remove,title:state==="uploading"?(russian?"Отменить загрузку":"Cancel upload"):labels.remove,onClick:onRemove');
  } else if (name === 'sidebar-files') {
    edit('searchDrawn,t,renderFactorySlot,useContextMenu})','searchDrawn,t,renderFactorySlot,renderSlot,useContextMenu})');
    edit('current:location?.current,currentRef','current:location?.current,renderGatewayActions:(absolutePath,entryType)=>renderSlot("gateway.files.row.actions",{absolutePath,entryType}),currentRef');
    const accessory='(0,react_jsx_runtime.jsx)(Accessory,{entry})';
    edit('children:'+accessory,'children:(0,react_jsx_runtime.jsxs)(react.Fragment,{children:['+accessory+',(kind==="file"||kind==="directory")&&input.renderGatewayActions?.(entry.path,kind)]})',3);
    edit('name:`sidebar.files.navigator`,scope:`session`,locale:NS,store','name:`sidebar.files.navigator`,scope:`session`,locale:NS,children:{"gateway.files.row.actions":{kind:"list",scope:"session"}},store');
  } else if (name === 'settings-account') {
    edit('function AccountMenu({','function AccountMenu({gatewayLocale,');
    edit('const beginSignIn=()=>{','const href=globalThis.document?.querySelector(".ai-gateway-return-bar > a.ai-gateway-return")?.getAttribute("href"),gatewayPath=href==="/app"||href==="/account/profile"?href:null;const beginSignIn=()=>{');
    edit('"aria-label":t(`menu`),','"aria-label":t(`menu`),"data-gateway-return-menu":gatewayPath?"":void 0,');
    edit('items:[{id:`settings`,','items:[...(gatewayPath?[{id:"gateway-return",label:gatewayLocale.getSnapshot().active==="ru"?"Вернуться в AI Gateway":"Back to AI Gateway",icon:(0,react_jsx_runtime.jsx)('+nativePrimitives+'.IconChevronLeftOutlineRegular,{size:16})}]:[]),{id:`settings`,');
    edit('onSelect:id=>{if(id===`settings`)','onSelect:id=>{if(id==="gateway-return"){if(gatewayPath)globalThis.location.assign(gatewayPath)}else if(id===`settings`)');
    if (alpha3) {
      edit('name:`settings.launcher`,locale:`settings.account`,inject:()=>operations},AccountMenu)',
        'name:`settings.launcher`,locale:`settings.account`,inject:()=>({...operations,gatewayLocale:ctx.locale})},AccountMenu)');
    } else {
      edit('inject:()=>operations,children:{"settings.launcher.notifications"', 'inject:()=>({...operations,gatewayLocale:ctx.locale}),children:{"settings.launcher.notifications"');
    }
  } else if (name === 'workspace') {
    edit('}}]})}function usePinState(', '}}]});'+archiveDeleteMenu+'}function usePinState(');
  } else if (name === 'deliverables') {
    edit('actions,t}){const reveal=host?.fileManager','actions,t,generatedImage}){if(generatedImage)return generatedImage;const reveal=host?.fileManager');
    edit('(PresentedFileCard,{file,cwd,','(PresentedFileCard,{file,generatedImage:'+generatedImageTest+'?renderSlot("gateway.deliverables.image",{file,sessionId}):null,cwd,');
    edit('children:{"deliverables.file.actions":','children:{"gateway.deliverables.image":{kind:"single",scope:"session"},"deliverables.file.actions":');
    edit('split:true,wrap:false,navigated:revision','split:true,wrap:true,navigated:revision');
    edit('const wrap=state?.wrap===true','const wrap=state?.wrap!==false');
    edit('split:false,wrap:false,t,retry:','split:false,wrap:true,t,retry:');
    edit('function DiffText({text,spans}){','const gatewayReviewWordDiff=('+createReviewWordDiff.toString()+')('+nativePrimitives+'.gatewayWordDiff);function DiffText({text,spans,wordRow}){');
    edit('children:spans===void 0?text:spans.map','children:wordRow?.wordParts?gatewayReviewWordDiff.render(wordRow,react_jsx_runtime.jsx,spans):spans===void 0?text:spans.map');
    edit('function hunkRows(hunk){','function hunkRows(hunk){if(hunk.gatewayWordRows)return hunk.gatewayWordRows;');
    for (const kind of ['del','add']) edit('text:row.text,kind:`'+kind+'`','text:row.text,wordParts:row.wordParts,kind:`'+kind+'`');
    edit('()=>renderedHunks(diff.hunks),[diff.hunks]','()=>gatewayReviewWordDiff.prepare(renderedHunks(diff.hunks),hunkRows),[diff.hunks]');
    for (const row of ['cell','row.left','row.right','row']) {
      const anchor='(DiffText,{text:'+row+(row==='row'?'.text,':'?.text??``,');
      edit(anchor,anchor+'wordRow:'+row+',');
      const css='FileDiff_module_css_default['+row+'.kind]}`,';
      edit(css,css+'style:gatewayReviewWordDiff.rowStyle('+row+'),');
    }
  } else if (name === 'web') {
    const {name: core}=nativeDiffCore(source);
    edit('function rW({diffs:e,','const gatewayNativeWordDiff=('+createWordDiff.toString()+')('+core+');function rW({diffs:e,');
    edit('x.useMemo(()=>tW(e),[e])','x.useMemo(()=>gatewayNativeWordDiff.annotate(tW(e)),[e])');
    edit('className:pe(sr.line,D7[D.kind]),children:D.text','className:pe(sr.line,D7[D.kind]),style:gatewayNativeWordDiff.rowStyle(D),children:gatewayNativeWordDiff.render(D,m.jsx)',2);
    edit('DiffBlock:rW,','gatewayWordDiff:gatewayNativeWordDiff,DiffBlock:rW,');
  }
  if (name !== 'web') new Script(source, {filename:name});
  return source;
}
