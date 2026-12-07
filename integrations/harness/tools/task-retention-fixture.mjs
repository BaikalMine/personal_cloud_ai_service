import { createServer } from 'node:http';
const tasks = new Map();
const state = { modelCalls: 0, begins: 0, touches: 0, ends: 0, invalidHeaders: 0, abortedStreams: 0 };
const sequence = [['skill', { name: 'reverse-engineer-anything' }],
  ['mcp__rea__tool_schema', { name: 'binary_session' }],
  ['mcp__rea__invoke', { name: 'binary_session', argumentsJson: '{}' }]];
createServer(async (req, res) => {
  if (req.url === '/qa/state') {
    res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify({ ...state, activeTasks: tasks.size }));
    return;
  }
  if (req.method === 'GET') {
    res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify({ object: 'list', data: [{ id: 'fixture', object: 'model' }] }));
    return;
  }
  let body = ''; for await (const chunk of req) body += chunk;
  const input = JSON.parse(body);
  if (req.url === '/harness/task') {
    if (input.action === 'begin') { state.begins++; tasks.set(input.taskId, input.sessionId); }
    else if (input.action === 'touch') { state.touches++; if (tasks.get(input.taskId) !== input.sessionId) { res.writeHead(503).end(); return; } }
    else if (input.action === 'end') { state.ends++; tasks.delete(input.taskId); }
    res.writeHead(200, { 'Content-Type': 'application/json' }).end('{"ok":true}');
    return;
  }
  const names = input.tools?.map(row => row.function?.name) || [];
  if (![...tasks.values()].includes(req.headers['x-ai-harness-session']) || !names.includes('skill') || names.includes('run_code')) {
    state.invalidHeaders++;
    res.writeHead(500).end('Fixture rejected task scope'); return;
  }
  const item = sequence[state.modelCalls++];
  res.writeHead(200, { 'Content-Type': 'text/event-stream' });
  const send = (delta, finish_reason) => res.write(`data: ${JSON.stringify({ id: 'fixture-'+state.modelCalls, object: 'chat.completion.chunk', created: 1, model: 'fixture', choices: [{ index: 0, delta, finish_reason }] })}\n\n`);
  if (process.env.QA_CANCEL_FIXTURE === 'true') {
    send({ role: 'assistant', content: 'Synthetic cancellation fixture.' }, null);
    res.on('close', () => { if (!res.writableEnded) state.abortedStreams++; });
    return;
  }
  if (item) { send({ role: 'assistant', tool_calls: [{ index: 0, id: 'call-'+state.modelCalls, type: 'function', function: { name: item[0], arguments: JSON.stringify(item[1]) } }] }, null); send({}, 'tool_calls'); }
  else { send({ role: 'assistant', content: 'Synthetic REA integration completed.' }, null); send({}, 'stop'); }
  res.end('data: [DONE]\n\n');
}).listen(3999, '127.0.0.1');
