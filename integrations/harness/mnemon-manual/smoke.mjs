// Run only as PID 1 in a fresh --network none container with /data and /workspace on tmpfs.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { readFile, readdir } from 'node:fs/promises';
import { createServer } from 'node:http';
import { networkInterfaces } from 'node:os';
import { setTimeout as delay } from 'node:timers/promises';

const mode = process.argv[2];
assert.ok(['baseline', 'manual'].includes(mode));
assert.equal(process.pid, 1);
assert.ok(Object.values(networkInterfaces()).flat().every(n => n.internal));
const mounts = await readFile('/proc/mounts', 'utf8');
for (const path of ['/data', '/workspace']) {
  assert.match(mounts, new RegExp(' ' + path + ' tmpfs '));
  assert.deepEqual(await readdir(path), []);
}
const marker = 'SYNTHETIC_MNEMON_' + randomUUID();
const toolMarker = 'SYNTHETIC_TOOL_WRITE_' + randomUUID();
const label = 'Synthetic prompt ' + randomUUID();
const requests = [];
let sentTool = false;
const mock = createServer(async (req, res) => {
  if (!req.url.endsWith('/chat/completions')) {
    res.writeHead(200, {'content-type':'application/json'}).end('{"data":[]}'); return;
  }
  let raw = '';
  for await (const chunk of req) raw += chunk;
  const body = JSON.parse(raw);
  const firstCall = JSON.stringify(body.messages).includes(label) && !sentTool;
  if (firstCall) requests.push({
    marker: JSON.stringify(body.messages).includes(marker),
    tools: (body.tools || []).map(t => t.function?.name),
  });
  const event = {id:'fixture', object:'chat.completion.chunk', model:'fixture-model',
    choices:[{index:0,delta:{role:'assistant',content:'Acknowledged.'},finish_reason:null}]};
  const end = {...event,choices:[{index:0,delta:{},finish_reason:'stop'}]};
  if (firstCall && requests.length === 2 && requests[1].tools.includes('mnemon_runtime_memory')) {
    sentTool = true;
    event.choices[0].delta = {role:'assistant',tool_calls:[{index:0,id:'call_synthetic',type:'function',
      function:{name:'mnemon_runtime_memory',arguments:JSON.stringify({action:'add',target:'user',content:toolMarker})}}]};
    end.choices[0].finish_reason = 'tool_calls';
  }
  res.writeHead(200,{'content-type':'text/event-stream'}).end(
    'data: '+JSON.stringify(event)+'\n\ndata: '+JSON.stringify(end)+'\n\ndata: [DONE]\n\n');
});
await new Promise(resolve => mock.listen(8099,'127.0.0.1',resolve));
const origin = 'http://127.0.0.1:3080';
const key = randomUUID();
const boot = spawn(process.execPath, ['/opt/harness/mnemon-entry.mjs'], {stdio:'ignore', env:{
  ...process.env, DSH_HOME:'/data/dsh', HARNESS_WORKSPACE:'/workspace', HARNESS_USER_MODE:'false',
  HARNESS_PUBLIC_URL:origin+'/harness/', HARNESS_TRUSTED_HOSTS:'127.0.0.1:3080',
  HARNESS_BIND_HOST:'127.0.0.1', HARNESS_BOOTSTRAP_KEY:key, HARNESS_MODEL_KEY:'synthetic-only',
  HARNESS_MODEL_URL:'http://127.0.0.1:8099/v1', HARNESS_PYTHON_ENV:'false',
  HARNESS_MODELS:JSON.stringify([{id:'fixture-model',name:'Fixture'}]),
}});
try {
  let cookie;
  for (let n=0; n<150 && !cookie; n++) {
    assert.equal(boot.exitCode,null,'fixture Harness exited');
    const res = await fetch('http://127.0.0.1:3082/session?host=127.0.0.1:3080',
      {headers:{authorization:'Bearer '+key},signal:AbortSignal.timeout(2000)}).catch(()=>null);
    if(res?.ok) cookie=(await res.json()).cookie.split(';')[0];
    if(!cookie) await delay(200);
  }
  assert.ok(cookie,'fixture pairing unavailable');
  async function rpc(method,args) {
    const res = await fetch(origin+'/api/'+method,{method:'POST',headers:{cookie,origin,'content-type':'application/json'},
      body:JSON.stringify({type:'client-request',rpcId:randomUUID(),method,payload:{args}}),signal:AbortSignal.timeout(20000)});
    assert.equal(res.status,200,method);
    const body = await res.json(); assert.equal(body.result?.ok,true,method);
    return body.result.value;
  }
  const memory = async (channel,endpoint,payload={}) => {
    const result = await rpc('dshMnemon/'+channel,{endpoint,payload});
    assert.equal(result.ok,true,channel+' '+endpoint); return result.value;
  };
  assert.equal((await memory('read','status-summary')).healthy,true);
  await memory('write','runtime-memory',{action:'add',target:'user',content:marker});
  assert.ok(JSON.stringify(await memory('read','runtime-memory')).includes(marker));
  for(let i=0;i<2;i++) {
    const sessionId=randomUUID();
    await rpc('session/create',{request:{sessionId,cwd:'/workspace'}});
    await rpc('session/prompt',{request:{sessionId,requestId:randomUUID(),mode:'queue',content:[{type:'text',
      text:i === 0 ? label : label + ': explicitly save this synthetic user preference: ' + toolMarker}]}});
    for(let n=0;n<100 && requests.length<=i;n++) await delay(100);
    assert.equal(requests.length,i+1,'fixture must observe actual prompt on wire');
    assert.equal(requests[i].marker,mode==='baseline','automatic snapshot on model wire');
  }
  assert.ok(JSON.stringify(await memory('read','runtime-memory')).includes(marker),'manual store survived turns');
  assert.ok(sentTool,'manually requested runtime-memory tool is advertised: ' + requests[1].tools.filter(n=>n?.startsWith('mnemon_')).join(','));
  let savedByTool = false;
  for(let n=0;n<100 && !savedByTool;n++) {
    savedByTool = JSON.stringify(await memory('read','runtime-memory')).includes(toolMarker);
    if (!savedByTool) await delay(100);
  }
  assert.ok(savedByTool,'manual tool write must be visible via the UI read RPC');
  console.log('PASS',mode,'authenticated UI RPC write/read; marker in model calls:', requests.map(x=>x.marker),
    'advertised Mnemon tools:',requests[0].tools.filter(n=>n?.startsWith('mnemon_')).length);
} finally {
  boot.kill(); mock.closeAllConnections(); mock.close();
}
