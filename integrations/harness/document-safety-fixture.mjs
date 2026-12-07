import { createServer } from 'node:http';
const original = 'Synthetic complete manuscript paragraph.\n'.repeat(500);
createServer(async (req, res) => {
  if (req.url === '/v1/models') return res.end(JSON.stringify({ data: [{ id: 'fixture-model', object: 'model' }] }));
  if (req.url !== '/v1/chat/completions') return res.writeHead(404).end();
  let raw = ''; for await (const chunk of req) raw += chunk;
  const input = JSON.parse(raw), results = input.messages.filter(message => message.role === 'tool'), step = results.length;
  const version = step === 4 || step === 8 ? JSON.stringify(results.at(-1).content).match(/[a-f0-9]{64}/)?.[0] : undefined;
  const calls = [
    ['write', { file_path: '/workspace/synthetic.md', content: original }],
    ['read', { file_path: '/workspace/synthetic.md' }],
    ['write', { file_path: '/workspace/synthetic.md', content: 'placeholder' }],
    ['document_versions', { action: 'list', path: '/workspace/synthetic.md' }],
    ['document_versions', { action: 'recover', path: '/workspace/synthetic.md', version }],
    ['bash', { command: 'cp /workspace/synthetic.md /workspace/shell.md', description: 'Create synthetic shell document' }],
    ['bash', { command: 'rm /workspace/shell.md', description: 'Delete synthetic shell document' }],
    ['document_versions', { action: 'list', path: '/workspace/shell.md' }],
    ['document_versions', { action: 'recover', path: '/workspace/shell.md', version }],
    ['bash', { command: '#'.padEnd(210000, 'x') + '\nprintf transport-ok > /workspace/large-command-ok.txt', description: 'Verify synthetic large command transport' }],
  ];
  const longOnly = raw.includes('large-command-fixture');
  const call = longOnly ? (step === 0 ? calls.at(-1) : undefined) : calls[step];
  const delta = call ? { role: 'assistant', tool_calls: [{ index: 0, id: `document-fixture-${step}`, type: 'function', function: { name: call[0], arguments: JSON.stringify(call[1]) } }] } : { role: 'assistant', content: 'Synthetic document safety check completed.' };
  res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' });
  res.end(`data: ${JSON.stringify({ id: 'document-fixture', object: 'chat.completion.chunk', created: 1, model: input.model, choices: [{ index: 0, delta, finish_reason: call ? 'tool_calls' : 'stop' }], usage: { prompt_tokens: 200, completion_tokens: 20, total_tokens: 220 } })}\n\ndata: [DONE]\n\n`);
}).listen(3099, '0.0.0.0');
