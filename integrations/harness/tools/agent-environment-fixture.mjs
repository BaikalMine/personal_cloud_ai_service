import { createServer } from 'node:http';
const tasks = new Set();
const state = { calls: 0, environmentVisible: false, nativeBash: false, begins: 0, ends: 0 };
createServer(async (req, res) => {
  if (req.method === 'GET') {
    res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify({ ...state, activeTasks: tasks.size }));
    return;
  }
  let text = ''; for await (const chunk of req) text += chunk;
  const input = JSON.parse(text);
  if (req.url === '/harness/task') {
    if (input.action === 'begin') { tasks.add(input.taskId); state.begins++; }
    if (input.action === 'end') { tasks.delete(input.taskId); state.ends++; }
    res.writeHead(200, { 'Content-Type': 'application/json' }).end('{"ok":true}'); return;
  }
  state.environmentVisible ||= JSON.stringify(input.messages).includes('Managed local-agent environment:');
  state.nativeBash ||= input.tools.some(tool => tool.function.name === 'bash');
  const step = ++state.calls;
  res.writeHead(200, { 'Content-Type': 'text/event-stream' });
  function send(delta, finish_reason) {
    res.write(`data: ${JSON.stringify({ id: `qa-${step}`, object: 'chat.completion.chunk', created: 1,
      model: 'fixture', choices: [{ index: 0, delta, finish_reason }] })}\n\n`);
  }
  if (step === 1) {
    const command = 'python3 -m pip --version && curl -fsS --max-time 20 https://pypi.org/simple/pyfiglet/ -o /tmp/qa-public-response && test -s /tmp/qa-public-response && echo ENVIRONMENT_OK';
    send({ role: 'assistant', tool_calls: [{ index: 0, id: 'qa-bash', type: 'function',
      function: { name: 'bash', arguments: JSON.stringify({ description: 'Check Python and public HTTP access', command }) } }] }, null);
    send({}, 'tool_calls');
  } else {
    const success = JSON.stringify(input.messages).includes('ENVIRONMENT_OK');
    send({ role: 'assistant', content: success ? 'ENVIRONMENT_CHECK_COMPLETE' : 'ENVIRONMENT_CHECK_FAILED' }, null);
    send({}, 'stop');
  }
  res.end('data: [DONE]\n\n');
}).listen(3999, '127.0.0.1');
