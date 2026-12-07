import assert from 'node:assert/strict';
import http from 'node:http';
import { once } from 'node:events';
import { Context } from '@deepseek-ai/cordis';
import { LlmRuntime } from '@deepseek-ai/dsh-llm';
import { apply as applyPiAi, Config as PiAiConfig } from '@deepseek-ai/dsh-llm-pi-ai';

// Only synthetic data and a loopback fixture are used; no configured services
// or user sessions are opened. Durations are scaled down from production.
const GAP_MS = 300;
const MODEL = 'synthetic-model';
const PROVIDER = 'ollama-local';
process.env.HARNESS_SYNTHETIC_MODEL_KEY = 'synthetic-key';
delete process.env.HARNESS_TASK_RETENTION;

async function fixture() {
  let requests = 0;
  const sockets = new Set();
  const server = http.createServer((req, res) => {
    requests++;
    req.resume();
    req.on('end', () => {
      res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' });
      res.flushHeaders();
      const send = (delta, finish_reason = null) => res.write(`data: ${JSON.stringify({ id:'synthetic', object:'chat.completion.chunk', model:MODEL, choices:[{ index:0, delta, finish_reason }] })}\n\n`);
      send({ role:'assistant', tool_calls:[{ index:0, id:'call-synthetic', type:'function', function:{ name:'synthetic_tool', arguments:'{"value":' } }] });
      const timer = setTimeout(() => {
        if (res.destroyed) return;
        send({ tool_calls:[{ index:0, function:{ arguments:'"done"}' } }] });
        send({}, 'tool_calls');
        res.end('data: [DONE]\n\n');
      }, GAP_MS);
      res.on('close', () => clearTimeout(timer));
    });
  });
  server.on('connection', socket => { sockets.add(socket); socket.on('close', () => sockets.delete(socket)); });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  return {
    url:`http://127.0.0.1:${server.address().port}/v1`,
    count:() => requests,
    async close() { for (const socket of sockets) socket.destroy(); await new Promise((resolve, reject) => server.close(err => err ? reject(err) : resolve())); },
  };
}

async function runCase(baseURL, timeout, signal, onChunk = () => {}) {
  const ctx = new Context();
  const llm = new LlmRuntime(ctx);
  const config = PiAiConfig({ providers:{ [PROVIDER]:{
    api:'openai-completions', baseURL, apiKeyEnv:'HARNESS_SYNTHETIC_MODEL_KEY',
    streamIdleTimeoutMs:timeout, retryPolicy:{ mode:'normal', maxRetries:0 },
    models:[{ id:MODEL, name:MODEL, contextWindow:65536, maxTokens:1024, input:['text'] }],
  } } });
  try {
    await ctx.plugin({ inject:['llm'], apply:scope => applyPiAi(scope, config) });
    const chunks = [];
    for await (const chunk of llm.stream({ provider:PROVIDER, model:MODEL, signal,
      messages:[{ role:'user', content:[{ type:'text', text:'Synthetic request' }] }],
      tools:[{ name:'synthetic_tool', description:'Synthetic tool', parameters:{ type:'object', properties:{ value:{type:'string'} } } }],
    })) { chunks.push(chunk); onChunk(chunk); }
    return chunks;
  } finally { await ctx.fiber.dispose(); }
}

const server = await fixture();
try {
  let before = server.count();
  const completed = await runCase(server.url, 1500);
  assert.equal(server.count() - before, 1, 'long-budget call must not retry');
  assert(completed.some(chunk => chunk.type === 'tool-call-delta'), 'tool stream did not start');
  assert(completed.filter(chunk => chunk.type === 'tool-call-delta').map(chunk => chunk.argumentsDelta).join('').includes('done'), 'delayed tool arguments missing');
  assert(completed.some(chunk => chunk.type === 'finish' && chunk.reason.kind === 'tool-calls'), 'delayed tool stream did not complete');

  before = server.count();
  const timedOut = await runCase(server.url, 80);
  assert.equal(server.count() - before, 1, 'timed-out call must not retry');
  assert(timedOut.some(chunk => chunk.type === 'finish' && chunk.reason.kind === 'error' && /stream idle timeout/i.test(JSON.stringify(chunk.reason))), 'short budget must report idle timeout');

  before = server.count();
  const controller = new AbortController();
  const cancelled = await runCase(server.url, 1500, controller.signal, chunk => {
    if (chunk.type === 'tool-call-delta') controller.abort(new Error('synthetic cancellation'));
  });
  assert(cancelled.some(chunk => chunk.type === 'finish' && chunk.reason.kind === 'aborted'), 'caller cancellation must propagate as aborted');
  assert.equal(server.count() - before, 1, 'cancelled call must not retry');
  console.log('PASS: delayed tool stream, idle timeout, cancellation, and no replay');
} finally { await server.close(); }
