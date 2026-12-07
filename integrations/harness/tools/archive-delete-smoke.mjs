// Run in the candidate container with no network and only a temporary writable filesystem.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { createHash, randomUUID } from 'node:crypto';
import { chmod, mkdtemp, mkdir, readFile, readdir, rename, symlink, unlink, writeFile } from 'node:fs/promises';
import { request } from 'node:http';
import { setTimeout as delay } from 'node:timers/promises';
import { basename, join } from 'node:path';
import { networkInterfaces } from 'node:os';
import { DatabaseSync } from 'node:sqlite';
import { runInNewContext } from 'node:vm';

assert.equal(process.env.HARNESS_ARCHIVE_DELETE_SMOKE, 'true');
assert.ok(Object.values(networkInterfaces()).flat().every(address => address.internal));
const data = await mkdtemp('/tmp/archive-delete-');
const home = join(data, 'dsh'), cwd = join(data, 'workspace'), shared = join(cwd, 'shared.txt');
await mkdir(cwd);
await mkdir(home, { mode:0o700 });
await writeFile(shared, 'shared synthetic file\n');
const key = randomUUID(), host = 'archive-fixture.invalid', origin = 'https://' + host;
let child, stopped, headers;
function call(port, path, headers, body) {
  return new Promise((resolve, reject) => {
    const req = request({ host:'127.0.0.1', port, path, headers, method:body === undefined ? 'GET' : 'POST' }, response => {
      let text = '';
      response.setEncoding('utf8');
      response.on('data', chunk => { text += chunk; });
      response.on('end', () => resolve({ status:response.statusCode, text }));
      response.on('error', reject);
    });
    req.setTimeout(15000, () => req.destroy(new Error('Request timed out: ' + path)));
    req.on('error', reject);
    req.end(body === undefined ? undefined : JSON.stringify(body));
  });
}
async function start() {
  child = spawn(process.execPath, ['/opt/harness/entry.mjs'], {
    cwd, stdio:['ignore','inherit','inherit'],
    env:{ ...process.env, HOME:cwd, XDG_CACHE_HOME:join(data,'cache'), DSH_HOME:home,
      HARNESS_WORKSPACE:cwd, HARNESS_BIND_HOST:'127.0.0.1', HARNESS_PUBLIC_URL:origin+'/',
      HARNESS_TRUSTED_HOSTS:host, HARNESS_BOOTSTRAP_KEY:key, HARNESS_MODEL_KEY:randomUUID(),
      HARNESS_MODEL_URL:'http://127.0.0.1:1/v1', HARNESS_MODELS:JSON.stringify([{id:'synthetic',name:'Synthetic'}]),
      HARNESS_PYTHON_ENV:'false', HARNESS_REA_ENABLED:'false', HARNESS_PRIVATE_DIAGNOSTICS:'false',
      HARNESS_DOCUMENT_PROTECTION:'false', HARNESS_TASK_RETENTION:'false', HARNESS_UPLOAD_RETENTION_URL:'',
    },
  });
  stopped = once(child, 'exit');
  for (let attempt = 0; attempt < 80 && child.exitCode === null; attempt++) {
    const bootstrap = await call(3082, '/session?host='+host, { Authorization:'Bearer '+key }).catch(() => null);
    if (bootstrap?.status === 200) {
      headers = { Host:host, Origin:origin, Cookie:JSON.parse(bootstrap.text).cookie.split(';')[0], 'Content-Type':'application/json' };
      return;
    }
    await delay(250);
  }
  throw new Error('Test Harness did not start');
}
async function stop() {
  if (!child) return;
  child.kill('SIGTERM');
  const timeout = setTimeout(() => child.kill('SIGKILL'), 3000);
  try { await stopped; } finally { clearTimeout(timeout); child = undefined; }
}
async function rpc(method, args) {
  const response = await call(3080, '/api/'+method, headers, {
    type:'client-request', rpcId:randomUUID(), method, payload:{args},
  });
  assert.equal(response.status, 200, method);
  const result = JSON.parse(response.text).result;
  assert.equal(result.ok, true, response.text);
  return result.value;
}
async function memory(sessionId, action, input = {}) {
  const response = await call(3080, '/api/gateway-chat-memory/manage', headers, {sessionId, action, ...input});
  const result = JSON.parse(response.text);
  assert.equal(result.ok, true, response.text);
  return result.value;
}
const endpoint = '/api/gateway-archive/delete';
async function remove(body, status, code) {
  const result = await call(3080, endpoint, headers, body);
  assert.equal(result.status, status, result.text);
  assert.deepEqual(JSON.parse(result.text), code ? {ok:false,error:{code}} : {ok:true});
}
const archive = sessionId => rpc('workspace/archiveSession', {request:{sessionId}});
const archiveIds = async () => (await rpc('workspace/unarchiveSession', {request:{sessionId:'missing-probe'}})).archivedSessionIds;
const list = async () => (await rpc('session/list', {_request:{}})).items;
const id = 'synthetic-delete-live', cold = 'synthetic-delete-cold', keep = 'synthetic-keep';
const historyDir = async sessionId => (await readdir(home, {recursive:true})).find(path => basename(path) === sessionId);
const scope = sessionId => createHash('sha256').update(sessionId).digest('hex');
function checkMemoryRows(sessionId, count, links) {
  const db = new DatabaseSync(join(home,'chat-memory','records.sqlite'), { readOnly:true });
  try {
    for (const [table, expected] of [['records', count], ['relations', links]]) {
      assert.equal(db.prepare(`SELECT count(*) AS n FROM ${table} WHERE session = ?`).get(scope(sessionId)).n, expected);
    }
  } finally { db.close(); }
}

async function verifyMenu() {
  const client = await readFile('/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-workspace/lib/client.js', 'utf8');
  const start = client.indexOf('function registerSessionMenus(');
  const end = ['//#region lib/types/client/session-actions/PinSession.js','function usePinState(']
    .map(marker => client.indexOf(marker,start)).filter(pos => pos > start).sort((a,b)=>a-b)[0];
  assert.ok(start >= 0 && end > start, 'Unsupported session-menu bundle');
  const menu = client.slice(start,end);
  const registrations = new Map(), requests = [];
  let confirm = false, canRestore = true;
  const ctx = {
    locale:{ bind:() => key => key, getSnapshot:() => ({active:'ru'}) },
    workspaces:{list:{getSnapshot:() => ({archivedSessionIds:[id]})}},
    remoteAccess:{source:() => ({getSnapshot:() => canRestore})},
    effect:fn => fn(),
    contextMenus:{register:entry => registrations.set(entry.id, entry)},
  };
  runInNewContext(menu + '\nregisterSessionMenus(ctx, {});', {
    ctx, URL, document:{baseURI:'https://example.invalid/harness/'},
    window:{confirm:() => confirm,alert:() => assert.fail('Unexpected alert')},
    fetch:async (url, options) => {
      requests.push({url:String(url),body:JSON.parse(options.body)});
      return {ok:true,json:async () => ({ok:true})};
    },
  });
  const resolve = registrations.get('session.permanent-delete').resolve;
  assert.equal(resolve({sessionId:keep}).length, 0);
  canRestore = false;
  assert.equal(resolve({sessionId:id}).length, 0);
  canRestore = true;
  const action = resolve({sessionId:id,displayTitle:'Synthetic chat'})[0];
  assert.equal(action.danger, true);
  await action.run();
  assert.equal(requests.length, 0);
  confirm = true;
  await action.run();
  assert.deepEqual(requests,[{url:'https://example.invalid/harness/api/gateway-archive/delete',body:{sessionId:id,confirm:true}}]);
  console.log('PASS: native menu only for authorized archive entries; Cancel does not submit.');
}

try {
  await verifyMenu();
  await start();
  for (const sessionId of [id, cold, keep]) {
    await rpc('session/create', {request:{sessionId,cwd}});
    await rpc('session/rename', {request:{sessionId,title:'Synthetic '+sessionId}});
    await memory(sessionId, 'add', {text:'Fact one for '+sessionId});
  }
  const records = (await memory(id,'list')).records;
  const second = (await memory(id,'add',{text:'Second fact'})).record;
  await memory(id,'link',{fromId:records[0].id,toId:second.id,relation:'supports'});
  checkMemoryRows(id, 2, 1);
  const usage = await memory(id,'usage');
  assert.deepEqual([usage.chat.facts,usage.chat.links,usage.profile.facts,usage.profile.links],[2,1,4,1]);
  assert.equal(usage.limitBytes,50*1024*1024);
  assert.equal(usage.remainingBytes + usage.profile.bytes, usage.limitBytes);
  assert.ok(usage.profile.bytes > usage.chat.bytes && usage.chat.bytes > 0);
  const overview = await memory(id,'graphOverview',{page:0});
  assert.deepEqual(overview.totals,{nodes:2,edges:1});
  assert.deepEqual(overview.nodes.map(node=>node.id),[records[0].id,second.id]);
  assert.equal(overview.edges[0].relation,'supports');
  assert.equal(overview.nextPage,null);
  const unauthenticated = await call(3080, endpoint, {...headers,Cookie:''}, {sessionId:id,confirm:true});
  assert.ok([401,403].includes(unauthenticated.status), unauthenticated.status);
  await remove({sessionId:'../escape',confirm:true},400,'invalid_request');
  await remove({sessionId:id,confirm:true},409,'not_archived');
  assert.ok((await archive(id)).archivedSessionIds.includes(id));
  await remove({sessionId:id,confirm:false},400,'invalid_request');
  assert.ok((await list()).some(item => item.sessionId === id && item.agentAvailable));
  const liveDir = join(home, await historyDir(id));
  await symlink(shared, join(liveDir, 'unexpected.txt'));
  await remove({sessionId:id,confirm:true},500,'unsafe_storage');
  assert.equal(await readFile(shared,'utf8'),'shared synthetic file\n');
  checkMemoryRows(id, 2, 1);
  await unlink(join(liveDir,'unexpected.txt'));
  assert.ok((await rpc('workspace/unarchiveSession',{request:{sessionId:id}})).archivedSessionIds.every(value => value !== id));
  await archive(id);
  await remove({sessionId:id,confirm:true},200);
  assert.equal(await historyDir(id), undefined);
  checkMemoryRows(id, 0, 0);
  assert.ok(!(await list()).some(item => item.sessionId === id));
  await remove({sessionId:id,confirm:true},409,'not_archived');
  await archive(cold);
  assert.ok(await historyDir(cold));
  console.log('PASS: live archived chat removed; no confirmation, unarchived chat and unexpected file refused.');

  await stop();
  await start();
  assert.ok(!(await list()).some(item => item.sessionId === id));
  assert.ok((await list()).some(item => item.sessionId === cold && !item.agentAvailable));
  assert.ok((await archiveIds()).includes(cold));
  const memoryDir = join(home, 'chat-memory');
  const coldDir = await historyDir(cold);
  await chmod(memoryDir, 0o755);
  await remove({sessionId:cold,confirm:true},500,'delete_failed');
  await chmod(memoryDir, 0o700);
  assert.equal(await historyDir(cold), coldDir);
  assert.ok((await list()).some(item => item.sessionId === cold));
  checkMemoryRows(cold, 1, 0);
  // Simulate a host exiting after the atomic rename but before cleanup.
  await stop();
  await rename(join(home,coldDir), join(home,'archive-delete',cold));
  await start();
  assert.equal(await historyDir(cold), join('archive-delete',cold));
  assert.ok((await archiveIds()).includes(cold));
  const restore = await call(3080,'/api/workspace/unarchiveSession',headers,{
    type:'client-request',rpcId:randomUUID(),method:'workspace/unarchiveSession',payload:{args:{request:{sessionId:cold}}},
  });
  assert.equal(JSON.parse(restore.text).result.ok,false);
  await remove({sessionId:cold,confirm:true},200);
  assert.equal(await historyDir(cold), undefined);
  assert.deepEqual(await archiveIds(), []);
  checkMemoryRows(cold, 0, 0);
  checkMemoryRows(keep, 1, 0);
  const remaining = await memory(keep,'usage');
  assert.deepEqual(remaining.chat,remaining.profile);
  assert.equal(remaining.profile.facts,1);
  assert.ok(remaining.remainingBytes > usage.remainingBytes);
  assert.equal((await list()).find(item => item.sessionId === keep)?.projections?.values?.title, 'Synthetic '+keep);
  assert.ok(await historyDir(keep));
  assert.equal(await readFile(shared,'utf8'), 'shared synthetic file\n');
  if(process.env.HARNESS_REVIEW_RELEASE_SMOKE==='true'){
    const first=(await memory(keep,'list')).records[0];
    const duplicate=(await memory(keep,'add',{text:first.text})).record;
    const review=async(action,fields)=>{
      const response=await call(3080,'/api/gateway-memory-review',headers,{action,sessionId:keep,...fields});
      assert.equal(response.status,200);
      const result=JSON.parse(response.text);
      assert.equal(result.ok,true,response.text);
      return result.value;
    };
    const preview=await review('preview',{ids:[first.id,duplicate.id],kind:'merge'});
    assert.equal(preview.state,'ready');
    assert.equal((await memory(keep,'list')).records.length,2);
    assert.equal((await review('apply',{draftId:preview.id,confirm:true})).state,'applied');
    assert.equal((await memory(keep,'list')).records.length,1);
    assert.equal((await review('undo',{operationId:preview.id,confirm:true})).state,'undone');
    assert.equal((await memory(keep,'list')).records.length,2);
    console.log('PASS: authenticated Harness review preview, confirmed apply and durable undo.');
  }
  console.log('PASS: cold archived chat and retry after storage error; neighbouring chat, facts and shared file preserved.');
} finally { await stop(); }
