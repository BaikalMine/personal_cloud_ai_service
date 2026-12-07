import { createServer } from 'node:http';

// Synthetic traffic only. The safety ceiling prevents an accidental infinite loop.
const scenarios = ['success', 'limit', 'cancel', 'duplicate', 'no-progress', 'tool'];
const stats = Object.fromEntries(scenarios.map(name => [name, { calls: 0, disconnected: 0, replayed: [] }]));
const ceiling = 20;
const marker = /auto-continue-fixture-(success|limit|cancel|duplicate|no-progress|tool)/g;
const sendJson = (res, value) => { res.writeHead(200, { 'content-type': 'application/json' }); res.end(JSON.stringify(value)); };

createServer(async (req, res) => {
  const path = new URL(req.url, 'http://fixture').pathname;
  if (req.method === 'GET' && path === '/metrics') return sendJson(res, { fixture: 'auto-continue-v1', ceiling, scenarios: stats });
  if (req.method === 'GET' && path === '/v1/models') return sendJson(res, { data: [{ id: 'fixture-model', object: 'model', owned_by: 'fixture' }] });
  if (req.method !== 'POST') return res.writeHead(404).end();
  let raw = '';
  try {
    for await (const chunk of req) {
      raw += chunk;
      if (raw.length > 2_000_000) return res.writeHead(413).end();
    }
    const body = JSON.parse(raw);
    if (path === '/harness/task') return sendJson(res, { ok: true });
    if (path !== '/v1/chat/completions') return res.writeHead(404).end();
    const messages = Array.isArray(body.messages) ? body.messages : [];
    const matches = [...JSON.stringify(messages).matchAll(marker)];
    const scenario = matches.at(-1)?.[1];
    const record = scenario && stats[scenario];
    const call = record ? ++record.calls : 0;
    if (record) record.replayed.push(messages.some(message => message.role === 'assistant' && JSON.stringify(message.content).includes(`fixture-${scenario}-part-1`)));
    if (call > ceiling) return res.writeHead(429).end('Synthetic safety ceiling reached');
    res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-store' });
    let finished = false;
    res.on('close', () => { if (!finished && record) record.disconnected++; });
    const emit = (delta, finish_reason = null) => res.write(`data: ${JSON.stringify({ id: 'auto-continue-fixture', object: 'chat.completion.chunk', created: 1, model: body.model, choices: [{ index: 0, delta, finish_reason }] })}\n\n`);
    if (scenario === 'tool' && call === 1) {
      emit({role:'assistant',tool_calls:[{index:0,id:'fixture-tool',type:'function',function:{name:'bash',arguments:JSON.stringify({description:'Synthetic read-only command',command:'printf synthetic-tool'})}}]},'tool_calls');
      finished=true;res.end('data: [DONE]\n\n');return;
    }
    const text = scenario === 'duplicate' ? 'identical synthetic output repeated each time' : scenario ? `fixture-${scenario}-part-${call}` : 'Fixture ready.';
    emit(scenario === 'no-progress' ? {role:'assistant',reasoning_content:text} : {role:'assistant',content:text});
    // Hold the second response until the client cancels or the bounded timer expires.
    if (scenario === 'cancel' && call === 2) await new Promise(resolve => { const timer = setTimeout(resolve, 15000); res.once('close', () => { clearTimeout(timer); resolve(); }); });
    if (res.destroyed) return;
    const reason = !scenario || (scenario === 'success' && call === 2) ? 'stop' : 'length';
    emit({}, reason);
    finished = true;
    res.end('data: [DONE]\n\n');
  } catch {
    if (!res.headersSent) res.writeHead(400);
    res.end();
  }
}).listen(3099, '0.0.0.0', () => console.log('Synthetic auto-continue fixture listening on 3099'));
