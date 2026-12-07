import { createServer } from 'node:http';
createServer(async (req, res) => {
  if (req.url === '/v1/models') return res.end(JSON.stringify({data:[{id:'fixture-model',object:'model'}]}));
  if (req.url !== '/v1/chat/completions') return res.writeHead(404).end();
  let raw = ''; for await (const chunk of req) raw += chunk;
  const input = JSON.parse(raw);
  const text = input.messages.filter(m => m.role === 'user').at(-1)?.content;
  res.writeHead(200, {'Content-Type':'text/event-stream'});
  const emit = (content, finish_reason = null) => res.write(`data: ${JSON.stringify({id:'queue-fixture',object:'chat.completion.chunk',created:1,model:input.model,choices:[{index:0,delta:{role:'assistant',content},finish_reason}]})}\n\n`);
  emit('Synthetic running. ');
  if (raw.includes('queue-start') && !raw.includes('queue-correction')) await new Promise(resolve => setTimeout(resolve, 20000));
  if (!res.destroyed) { emit('Synthetic done.', 'stop'); res.end('data: [DONE]\n\n'); }
}).listen(3099,'0.0.0.0');
