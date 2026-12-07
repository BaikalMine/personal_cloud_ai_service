// Pipe into an isolated candidate image (network none, read-only, executable tmpfs /tmp).
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { randomUUID } from 'node:crypto';
import { mkdtemp, mkdir, readFile, readdir, writeFile } from 'node:fs/promises';
import { request } from 'node:http';
import { setTimeout as delay } from 'node:timers/promises';
import { join } from 'node:path';
import { networkInterfaces } from 'node:os';

assert.equal(process.env.HARNESS_SYNTHETIC_TRANSFER_SMOKE, 'true');
assert.ok(Object.values(networkInterfaces()).flat().every(address => address.internal), 'Test must have no network');
const data = await mkdtemp('/tmp/transfer-smoke-');
const workspace = join(data, 'workspace');
const sourceRoot = join(workspace, 'source');
const targetRoot = join(workspace, 'target');
const sourcePath = join(sourceRoot, 'fixture-folder');
const destination = join(targetRoot, 'destination');
const notePath = join(sourceRoot, 'notes.md');
await mkdir(join(sourcePath, 'nested'), { recursive:true });
await mkdir(join(sourcePath, 'empty'));
await mkdir(destination, {recursive:true});
await mkdir(join(sourceRoot, 'local-copy'));
await mkdir(join(data, 'dsh'), {mode:0o700});
await writeFile(join(sourcePath, 'nested', 'fixture.bin'), Buffer.from([0,1,127,255]));
await writeFile(notePath, '# Test notes\n');
const key = randomUUID();
const host = 'transfer-fixture.invalid';
const origin = 'https://' + host;
const child = spawn(process.execPath, ['/opt/harness/entry.mjs'], {
  cwd:workspace, stdio:['ignore','inherit','inherit'],
  env:{...process.env, HOME:workspace, XDG_CACHE_HOME:join(data,'cache'), DSH_HOME:join(data,'dsh'),
    HARNESS_WORKSPACE:workspace,HARNESS_BIND_HOST:'127.0.0.1',HARNESS_PUBLIC_URL:origin+'/',
    HARNESS_TRUSTED_HOSTS:host,HARNESS_BOOTSTRAP_KEY:key,HARNESS_MODEL_KEY:randomUUID(),
    HARNESS_MODEL_URL:'http://127.0.0.1:1/v1',HARNESS_MODELS:JSON.stringify([{id:'synthetic',name:'Synthetic'}]),
    HARNESS_PYTHON_ENV:'false',HARNESS_REA_ENABLED:'false',HARNESS_PRIVATE_DIAGNOSTICS:'false',
    HARNESS_DOCUMENT_PROTECTION:'false',HARNESS_TASK_RETENTION:'false',HARNESS_UPLOAD_RETENTION_URL:'',
  },
});
const stopped = once(child,'exit');
function call(port,path,headers={},body) {
  return new Promise((resolve,reject)=>{
    const req=request({host:'127.0.0.1',port,path,headers,method:body===undefined?'GET':'POST'},response=>{
      let text='';response.setEncoding('utf8');
      response.on('data',chunk=>{text+=chunk;});
      response.on('end',()=>resolve({status:response.statusCode,body:text}));
      response.on('error',reject);
    });
    req.setTimeout(10000,()=>req.destroy(new Error('Request timed out')));
    req.on('error',reject);
    req.end(body===undefined?undefined:JSON.stringify(body));
  });
}
try {
  let bootstrap;
  for (let attempt=0;attempt<80 && child.exitCode===null;attempt++) {
    bootstrap=await call(3082,'/session?host='+host,{Authorization:'Bearer '+key}).catch(()=>null);
    if (bootstrap?.status===200) break;
    await delay(250);
  }
  assert.equal(bootstrap?.status,200,'Test Harness did not start');
  const headers={Host:host,Origin:origin,Cookie:JSON.parse(bootstrap.body).cookie.split(';')[0],'Content-Type':'application/json'};
  async function post(path,body) {
    const response=await call(3080,path,headers,body);
    assert.equal(response.status,200,path);
    return JSON.parse(response.body);
  }
  async function rpc(method,args) {
    return (await post('/api/'+method,{type:'client-request',rpcId:randomUUID(),method,payload:{args}})).result;
  }
  const [sessionId,otherSessionId]=['transfer-source','transfer-destination'];
  for (const [id,cwd] of [[sessionId,sourceRoot],[otherSessionId,targetRoot]]) {
    assert.equal((await rpc('session/create',{request:{sessionId:id,cwd}})).ok,true);
    assert.equal((await rpc('session/rename',{request:{sessionId:id,title:'Synthetic '+id}})).ok,true);
  }
  const list=await rpc('session/list',{_request:{}});
  assert.equal(list.ok,true);
  assert.equal(list.value.items.find(item=>item.sessionId===otherSessionId)?.projections?.values?.title,'Synthetic '+otherSessionId);
  console.log('PASS: created and listed two chats with separate test workspaces.');

  if (process.env.HARNESS_SYNTHETIC_FOLDER_SMOKE === 'true') {
    const created=await rpc('workspace/create',{request:{path:sourceRoot}});
    assert.equal(created.ok,true,JSON.stringify(created));
    const folderId=created.value.workspace.workspaceId;
    assert.equal(typeof folderId,'string');
    for(const id of ['folder-first','folder-second']){
      const result=await rpc('session/create',{request:{sessionId:id,workspaceId:folderId}});
      assert.equal(result.ok,true,JSON.stringify(result));
    }
    const memory=(sessionId,action,extra={})=>post('/api/gateway-chat-memory/manage',{sessionId,action,...extra});
    async function ok(request){const result=await request;assert.equal(result.ok,true,JSON.stringify(result));return result.value;}
    const first=await ok(memory('folder-first','add',{text:'Synthetic shared fact A'}));
    const second=await ok(memory('folder-first','add',{text:'Synthetic shared fact B'}));
    await ok(memory('folder-first','link',{fromId:first.record.id,toId:second.record.id,relation:'supports'}));
    assert.equal((await ok(memory('folder-second','folderList',{folderId}))).records.length,0);
    const {sourceRevision,targetRevision,facts,links}=await ok(memory('folder-first','folderPreview',{folderId}));
    assert.deepEqual([facts.added,links.added],[2,1]);
    await ok(memory('folder-first','folderShare',{folderId,sourceRevision,targetRevision}));
    const shared=await ok(memory('folder-second','folderList',{folderId}));
    assert.deepEqual(shared.records.map(item=>item.text),['Synthetic shared fact A','Synthetic shared fact B']);
    assert.deepEqual((await ok(memory('folder-second','list'))).records,[]);
    assert.equal((await memory(otherSessionId,'folderList',{folderId})).error.code,'folder_unavailable');
    assert.equal((await memory('folder-second','folderDelete',{folderId,id:first.record.id,expectedRevision:targetRevision})).error.code,'conflict');
    await ok(memory('folder-second','folderDelete',{folderId,id:first.record.id,expectedRevision:shared.revision}));
    assert.equal((await ok(memory('folder-first','list'))).records.length,2);
    assert.equal((await ok(memory('folder-first','folderList',{folderId}))).records.length,1);
    const renamed=await rpc('workspace/rename',{request:{workspaceId:folderId,title:'Renamed synthetic folder'}});
    assert.equal(renamed.ok,true,JSON.stringify(renamed));
    assert.deepEqual((await ok(memory('folder-second','folderInfo'))).folder,{id:folderId,title:'Renamed synthetic folder'});
    assert.equal((await ok(memory('folder-second','folderList',{folderId}))).records.length,1);
    console.log('PASS: two native folder chats share copies, an outsider cannot read them, and removing a copy preserves the original.');
  }

  const memory=input=>post('/api/gateway-chat-memory/manage',{sessionId,...input});
  async function value(result) {
    const response=await result;
    assert.equal(response.ok,true,JSON.stringify(response));
    return response.value;
  }
  const first=(await value(memory({action:'add',text:'Synthetic project',aliases:['test project'],
    sources:[{file:'notes.md',line_from:1}]}))).record;
  const second=(await value(memory({action:'add',text:'Synthetic checklist'}))).record;
  const edge=(await value(memory({action:'link',fromId:first.id,toId:second.id,relation:'supports',note:'Synthetic relation'}))).edge;
  const targetFact=(await value(memory({action:'add',sessionId:otherSessionId,text:'Synthetic target fact'}))).record;
  const scope={otherSessionId,direction:'export'};
  const previewScope=parameters=>value(memory({action:'transferPreview',...parameters}));
  const commit=(parameters,{sourceRevision,targetRevision})=>memory({action:'transfer',...parameters,sourceRevision,targetRevision});
  const records=id=>value(memory({action:'list',sessionId:id,includeRevision:true}));
  const prioritizedFirst=(await value(memory({action:'setStatus',id:first.id,status:'important',expectedStatus:'normal'}))).record;
  const prioritizedSecond=(await value(memory({action:'setStatus',id:second.id,status:'critical',expectedStatus:'normal'}))).record;
  assert.equal(prioritizedFirst.status,'important');
  assert.equal(prioritizedSecond.status,'critical');
  const originalOrder=await records(sessionId);
  assert.equal((await value(memory({action:'moveFact',id:second.id,direction:'up',expectedRevision:originalOrder.revision}))).moved,true);
  assert.equal((await memory({action:'moveFact',id:second.id,direction:'down',expectedRevision:originalOrder.revision})).error.code,'conflict');
  assert.deepEqual((await records(sessionId)).records,[prioritizedSecond,prioritizedFirst]);
  console.log('PASS: priorities and revised order persisted; stale order cannot overwrite a newer one.');
  const preview=await previewScope(scope);
  assert.deepEqual(preview.facts,{added:2,skipped:0});
  assert.deepEqual(preview.links,{added:1,skipped:0});
  assert.deepEqual((await records(otherSessionId)).records,[targetFact]);
  await value(commit(scope,preview));
  assert.deepEqual((await records(sessionId)).records,[prioritizedSecond,prioritizedFirst]);
  assert.equal((await records(sessionId)).revision,preview.sourceRevision);
  assert.deepEqual((await records(otherSessionId)).records,[targetFact,prioritizedSecond,prioritizedFirst]);
  const graph=await value(memory({action:'graph',sessionId:otherSessionId,id:first.id}));
  assert.deepEqual(graph.edges,[edge]);
  assert.deepEqual(await readdir(targetRoot),['destination']);
  console.log('PASS: exported two facts, alias, source reference and a graph link; no files copied with memory.');

  const localFirst=(await value(memory({action:'update',sessionId:otherSessionId,id:first.id,text:'Target edited copy',expectedText:first.text}))).record;
  const repeated=await previewScope(scope);
  assert.deepEqual(repeated.facts,{added:0,skipped:2});
  assert.deepEqual(repeated.links,{added:0,skipped:1});
  await value(commit(scope,repeated));
  assert.deepEqual(await records(otherSessionId),{records:[targetFact,prioritizedSecond,localFirst],revision:repeated.targetRevision,nextCursor:null});

  const incoming={otherSessionId,direction:'import'};
  const stale=await previewScope(incoming);
  assert.deepEqual(stale.facts,{added:1,skipped:2});
  const updatedTarget=(await value(memory({action:'update',sessionId:otherSessionId,id:targetFact.id,
    expectedText:targetFact.text,text:'Updated synthetic target fact'}))).record;
  assert.equal((await commit(incoming,stale)).error.code,'conflict');
  assert.deepEqual((await records(sessionId)).records,[prioritizedSecond,prioritizedFirst]);
  await value(commit(incoming,await previewScope(incoming)));
  assert.deepEqual((await records(sessionId)).records,[prioritizedSecond,prioritizedFirst,updatedTarget]);
  assert.deepEqual((await records(otherSessionId)).records,[updatedTarget,prioritizedSecond,localFirst]);
  assert.equal((await memory({action:'transferPreview',...scope,otherSessionId:'not-a-chat'})).error.code,'session_unavailable');
  console.log('PASS: import, stale preview rejection, no duplicates and no overwrite of edited facts.');

  const file=input=>post('/api/gateway-files/manage',{sessionId,...input});
  async function copyItem(path,chat,folder) {
    const {version}=await value(file({action:'inspect',path}));
    return file({action:'copyToChat',path,targetSessionId:chat,targetFolder:folder,version});
  }
  await value(copyItem(notePath,otherSessionId,''));
  await value(copyItem(notePath,sessionId,'local-copy'));
  const expectedNote='# Test notes\n';
  const copiedNote=join(targetRoot,'notes.md');
  assert.equal(await readFile(copiedNote,'utf8'),expectedNote);
  assert.equal(await readFile(join(sourceRoot,'local-copy','notes.md'),'utf8'),expectedNote);
  await writeFile(notePath,'# Updated source\n');
  assert.equal((await copyItem(notePath,otherSessionId,'')).error.code,'exists');
  assert.equal(await readFile(copiedNote,'utf8'),expectedNote);
  assert.equal(await readFile(notePath,'utf8'),'# Updated source\n');
  console.log('PASS: file copy across chats and within one chat; duplicate name preserves both files.');

  await value(copyItem(sourcePath,otherSessionId,'destination'));
  const relative=join('nested','fixture.bin');
  const copiedFolder=join(destination,'fixture-folder');
  assert.deepEqual(await readFile(join(copiedFolder,relative)),await readFile(join(sourcePath,relative)));
  assert.deepEqual(await readdir(join(copiedFolder,'empty')),[]);
  assert.equal((await copyItem(sourcePath,otherSessionId,'destination')).error.code,'exists');
  assert.equal((await copyItem(sourcePath,sessionId,'fixture-folder/nested')).error.code,'copy_descendant');
  assert.deepEqual(await readdir(destination),['fixture-folder']);
  console.log('PASS: folder copy preserves nested binary data and empty folders; rejects collisions and recursive self-copy.');
} finally {
  child.kill('SIGTERM');
  await stopped;
}
