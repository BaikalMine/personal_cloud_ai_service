import { createServer } from 'node:http';

const retained = new Map();
const metrics = { chat_calls: 0, compact_calls: 0, active_leases: 0, model_without_lease: 0, lifecycle: [] };
const summary = '## Primary Request and Intent\n- Verify a neutral document review.\n\n## Progress\n- Two sample replies completed.\n\n## Next Steps\n- Continue the verification.';

createServer(async (request, response) => {
  const path = new URL(request.url, 'http://fixture').pathname;
  const json = value => { response.setHeader('Content-Type', 'application/json'); response.end(JSON.stringify(value)); };
  if (path === '/metrics') return json({ ...metrics, active_leases: retained.size });
  let raw = '';
  if (request.method === 'POST') for await (const chunk of request) raw += chunk;
  const body = raw ? JSON.parse(raw) : {};
  if (path === '/harness/task') {
    if (body.action === 'begin') retained.set(body.taskId, body.sessionId);
    if (body.action === 'end') retained.delete(body.taskId);
    if (body.action !== 'touch') metrics.lifecycle.push('lease:' + body.action);
    return json({ ok: true });
  }
  if (path === '/v1/models') return json({ data: [{ id: 'fixture-model', object: 'model', owned_by: 'fixture' }] });
  if (path !== '/v1/chat/completions' || request.method !== 'POST') return response.writeHead(404).end();
  if (![...retained.values()].includes(request.headers['x-ai-harness-session'])) {
    metrics.model_without_lease++;
    return response.writeHead(409).end('Synthetic request has no retained lease');
  }
  const last = body.messages?.at(-1);
  const lastText = typeof last?.content === 'string' ? last.content : (last?.content || []).filter(part => part.type === 'text').map(part => part.text).join('\n');
  const compact = lastText.includes('You are now acting as a compaction engine');
  if (compact) metrics.compact_calls++;
  else metrics.chat_calls++;
  metrics.lifecycle.push(compact ? 'compact' : 'chat');
  response.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' });
  const emit = (delta, finish_reason = null, usage) => response.write('data: ' + JSON.stringify({ id: 'compact-fixture', object: 'chat.completion.chunk', created: 1, model: body.model, choices: [{ index: 0, delta, finish_reason }], ...usage ? { usage } : {} }) + '\n\n');
  emit({ role: 'assistant', content: compact ? summary : 'Neutral verification ' });
  await new Promise(resolve => setTimeout(resolve, compact ? 250 : 5000));
  if (response.destroyed) return;
  if (!compact) emit({ content: 'complete.' });
  emit({}, 'stop', { prompt_tokens: 1800, completion_tokens: compact ? 50 : 10, total_tokens: compact ? 1850 : 1810 });
  response.end('data: [DONE]\n\n');
}).listen(3099, '0.0.0.0');
