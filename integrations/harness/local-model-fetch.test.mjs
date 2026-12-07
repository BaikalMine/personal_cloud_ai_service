import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { test } from 'node:test';
import { Agent, getGlobalDispatcher, setGlobalDispatcher } from 'undici';
import { localModelFetch } from './local-model-fetch.mjs';

test('local fetch tolerates silent streams while preserving cancellation', async () => {
  const original = getGlobalDispatcher();
  const limited = new Agent({ bodyTimeout: 200 });
  setGlobalDispatcher(limited);
  const server = createServer((_, res) => {
    res.writeHead(200, { 'Content-Type': 'text/event-stream' });
    res.write('data: start\n\n');
    setTimeout(() => res.end('data: done\n\n'), 1400).unref();
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const url = `http://127.0.0.1:${server.address().port}`;
  try {
    await assert.rejects(async () => (await fetch(url)).text(), error => error.cause?.code === 'UND_ERR_BODY_TIMEOUT');
    assert.equal(await (await localModelFetch(url)).text(), 'data: start\n\ndata: done\n\n');
    const controller = new AbortController();
    const response = await localModelFetch(url, { signal: controller.signal });
    controller.abort();
    await assert.rejects(() => response.text(), error => error.name === 'AbortError');
  } finally {
    server.closeAllConnections();
    await new Promise(resolve => server.close(resolve));
    setGlobalDispatcher(original);
    await limited.close();
  }
});
