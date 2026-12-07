import { createServer, request } from 'node:http';
const key = process.env.HARNESS_TENANT_KEY;
createServer(async (req, res) => {
  if (req.headers.authorization !== `Bearer ${key}`) { res.writeHead(403).end(); return; }
  if (req.url.endsWith('/access')) { res.setHeader('Content-Type', 'application/json'); res.end('{"allowed":true}'); return; }
  if (req.url.endsWith('/harness/task')) { res.setHeader('Content-Type', 'application/json'); res.end('{"ok":true}'); return; }
  if (req.url.endsWith('/v1/models')) { res.setHeader('Content-Type', 'application/json'); res.end('{"data":[{"id":"fixture-model","object":"model","owned_by":"fixture"}]}'); return; }
  if (req.url.endsWith('/v1/chat/completions')) {
    for await (const _ of req) {}
    res.writeHead(200, { 'Content-Type': 'text/event-stream' });
    const delta = { id: 'fixture', object: 'chat.completion.chunk', created: 1, model: 'fixture-model', choices: [{ index: 0, delta: { role: 'assistant', content: 'Synthetic response complete.' }, finish_reason: null }] };
    const end = { ...delta, choices: [{ index: 0, delta: {}, finish_reason: 'stop' }], usage: { prompt_tokens: 20, completion_tokens: 4, total_tokens: 24 } };
    res.end(`data: ${JSON.stringify(delta)}\n\ndata: ${JSON.stringify(end)}\n\ndata: [DONE]\n\n`); return;
  }
  res.setHeader('Content-Type', 'application/json'); res.end('{"data":[]}');
}).listen(8099, '127.0.0.1');
const uiServer = createServer((req, res) => {
  if (!req.url.startsWith('/harness/')) { res.writeHead(404).end(); return; }
  const headers = { ...req.headers, authorization: `Bearer ${key}`, 'x-harness-user': '201', 'accept-encoding': '' }; delete headers.cookie;
  const upstream = request({ hostname: '127.0.0.1', port: 8098, path: req.url.slice(8), method: req.method, headers, agent: false }, response => {
    const output = { ...response.headers }; delete output['set-cookie'];
    if (output['content-type']?.startsWith('text/html')) {
      let body = ''; response.setEncoding('utf8'); response.on('data', chunk => body += chunk); response.on('end', () => {
        body = body.replace('</body>', '<span id="gateway-upload-retention" hidden data-hours="24"></span></body>');
        output['content-length'] = Buffer.byteLength(body); res.writeHead(response.statusCode, output); res.end(body);
      });
    } else { res.writeHead(response.statusCode, output); response.pipe(res); }
  });
  upstream.on('error', () => { if (!res.headersSent) res.writeHead(502).end(); }); req.pipe(upstream);
});
uiServer.on('upgrade', (req, socket, head) => {
  if (!req.url.startsWith('/harness/')) { socket.destroy(); return; }
  const headers = { ...req.headers, authorization: `Bearer ${key}`, 'x-harness-user': '201' }; delete headers.cookie;
  const upstream = request({ hostname: '127.0.0.1', port: 8098, path: req.url.slice(8), method: req.method, headers });
  upstream.on('upgrade', (response, peer, upstreamHead) => {
    socket.on('error', () => peer.destroy());
    peer.on('error', () => socket.destroy());
    socket.write(`HTTP/1.1 ${response.statusCode} ${response.statusMessage}\r\n${response.rawHeaders.reduce((out, item, i, all) => i % 2 ? out : `${out}${item}: ${all[i + 1]}\r\n`, '')}\r\n`);
    if (upstreamHead.length) socket.write(upstreamHead);
    if (head.length) peer.write(head);
    socket.pipe(peer).pipe(socket);
  });
  upstream.on('error', () => socket.destroy()); upstream.end();
});
uiServer.listen(8096, '0.0.0.0');
