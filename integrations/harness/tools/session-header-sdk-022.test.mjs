import assert from 'node:assert/strict';
import http from 'node:http';
import { once } from 'node:events';
import test from 'node:test';
import { Context } from '@deepseek-ai/cordis';
import { LlmRuntime } from '@deepseek-ai/dsh-llm';
import { apply as applyPiAi, Config as PiAiConfig } from '@deepseek-ai/dsh-llm-pi-ai';

test('patched pi-ai sends the session header only for opted-in local calls', async t => {
  const prior = Object.fromEntries(['HARNESS_TASK_RETENTION','HARNESS_SYNTHETIC_MODEL_KEY'].map(k => [k,process.env[k]]));
  process.env.HARNESS_SYNTHETIC_MODEL_KEY = 'synthetic-key';
  t.after(() => { for (const [key,value] of Object.entries(prior)) value === undefined ? delete process.env[key] : process.env[key]=value; });
  const received = [], sockets = new Set();
  const server = http.createServer((req,res) => {
    received.push({session:req.headers['x-ai-harness-session']});
    req.resume();
    req.on('end',() => {
      res.writeHead(200,{'content-type':'text/event-stream'});
      const chunk = (delta,finish_reason=null) => `data: ${JSON.stringify({id:'synthetic',object:'chat.completion.chunk',model:'synthetic',choices:[{index:0,delta,finish_reason}]})}\n\n`;
      res.end(chunk({role:'assistant',content:'Synthetic response'})+chunk({},'stop')+'data: [DONE]\n\n');
    });
  });
  server.on('connection',socket => { sockets.add(socket); socket.on('close',()=>sockets.delete(socket)); });
  server.listen(0,'127.0.0.1');
  await once(server,'listening');
  t.after(async () => { for (const socket of sockets) socket.destroy(); await new Promise((resolve,reject) => server.close(err => err ? reject(err) : resolve())); });
  const ctx=new Context(); t.after(() => ctx.fiber.dispose());
  const llm=new LlmRuntime(ctx);
  const profile = {api:'openai-completions',baseURL:`http://127.0.0.1:${server.address().port}/v1`,apiKeyEnv:'HARNESS_SYNTHETIC_MODEL_KEY',
    retryPolicy:{mode:'normal',maxRetries:0},models:[{id:'synthetic',name:'synthetic',contextWindow:65536,maxTokens:1024,input:['text']}]};
  const config=PiAiConfig({providers:{'ollama-local':profile,'synthetic-other':profile}});
  await ctx.plugin({inject:['llm'],apply:scope => applyPiAi(scope,config)});
  async function call(provider,sessionId) {
    const chunks=[];
    for await (const chunk of llm.stream({provider,model:'synthetic',...(sessionId === undefined ? {} : {sessionId}),messages:[{role:'user',content:[{type:'text',text:'Synthetic input'}]}]})) chunks.push(chunk);
    const finish=chunks.find(chunk => chunk.type==='finish');
    assert.equal(finish?.reason.kind,'stop',JSON.stringify(finish?.reason));
  }
  process.env.HARNESS_TASK_RETENTION='true';
  await call('ollama-local','synthetic-parent');
  await call('ollama-local','synthetic-child');
  await call('synthetic-other','synthetic-foreign');
  await call('ollama-local');
  process.env.HARNESS_TASK_RETENTION='false';
  await call('ollama-local','synthetic-disabled');
  assert.deepEqual(received.map(item => item.session),['synthetic-parent','synthetic-child',undefined,undefined,undefined]);
});
