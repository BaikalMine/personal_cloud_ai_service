import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import { cp, mkdir, readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { setTimeout as delay } from 'node:timers/promises';

const workspace = '/workspace';
const profileMode = process.env.HARNESS_STORY_M1;
const home = { 'isolated-v2': '/story-m1-qa/dsh', 'admin-v2': '/data/dsh' }[profileMode];
assert.equal(process.env.STORY_QA_ISOLATED, 'true');
assert(home);
assert.equal(process.env.DSH_HOME, home);
assert.equal(process.env.HARNESS_MODEL_URL, 'http://127.0.0.1:1/v1');

const origin = 'http://127.0.0.1:3080', bootstrap = 'http://127.0.0.1:3082';
const fileName = 'story-smoke.md', fileText = 'The lighthouse lamp went dark. No one moved.\n';
const key = randomUUID(), model = 'watched-story-fixture';
const defaultV2 = process.env.STORY_QA_DEFAULT_V2 === 'true';
const expectCheckpoint = process.env.STORY_QA_EXPECT_CHECKPOINT !== 'off';
assert(expectCheckpoint || defaultV2, 'The legacy M1 fixture must verify checkpoint behavior');
const recorded = new Map();
const neighbor = Promise.withResolvers();
const marker = /QA_STORY_SMOKE_(PLAIN|WRITE|NEIGHBOR|AFTER|A1|CANCEL|AFTER_CANCEL|AUTO)\b/u;
const fixture = createServer(async (req, res) => {
  try {
    assert.equal(req.url, '/v1/chat/completions');
    let data = '';
    for await (const part of req) {
      data += part;
      assert(data.length <= 1024 * 1024, 'Unexpected fixture request size');
    }
    const completion = JSON.parse(data);
    const kind = completion.messages.findLast(message => message.role === 'user' &&
      !JSON.stringify(message.content).includes('Volatile story checkpoint.') && marker.test(JSON.stringify(message.content)));
    const type = JSON.stringify(kind?.content ?? '').match(marker)?.[1];
    assert(type, 'Unrecognized synthetic fixture request');
    const requests = recorded.get(type) ?? [];
    requests.push(completion);
    recorded.set(type, requests);
    assert(requests.length <= (type === 'WRITE' || type === 'AUTO' ? 2 : 1), 'Unexpected extra fixture request');
    const write = type === 'WRITE' && requests.length === 1;
    const auto = type === 'AUTO' && requests.length === 1;
    if (auto) {
      assert(defaultV2);
      const plain = completion.messages.flatMap(message => typeof message.content === 'string'
        ? [message.content] : (message.content ?? []).map(block => block.text ?? '')).join('\n');
      const catalog = plain.match(/<available_skills>([\s\S]*?)<\/available_skills>/u)?.[1];
      assert(catalog?.includes('`story-writing-v2`'), 'V2 missing from model-visible skill catalog');
      assert(!catalog.includes('`story-writing`'), 'Legacy skill still visible to model');
      assert(completion.tools?.some(tool => tool.function?.name === 'skill'), 'Model cannot load a skill');
    }
    if (type === 'NEIGHBOR') neighbor.resolve();
    if (write) {
      const timer = setTimeout(() => neighbor.reject(new Error('Parallel chat never reached the fixture')), 15000);
      try { await neighbor.promise; } finally { clearTimeout(timer); }
    }
    if (type === 'CANCEL') { await once(res, 'close'); return; }
    const delta = auto ? { role: 'assistant', tool_calls: [{ index: 0, id: 'story-dry-skill', type: 'function',
      function: { name: 'skill', arguments: JSON.stringify({ name: 'story-writing-v2' }) } }] }
      : write ? { role: 'assistant', tool_calls: [{ index: 0, id: 'story-dry-write', type: 'function',
      function: { name: 'write', arguments: JSON.stringify({ file_path: fileName, content: fileText }) } }] }
      : { role: 'assistant', content: 'Synthetic turn finished.' };
    const chunk = (delta, finish_reason) => ({ id: 'story-dry-model', object: 'chat.completion.chunk', created: 1, model,
      choices: [{ index: 0, delta, finish_reason }] });
    res.writeHead(200, { 'content-type': 'text/event-stream' });
    res.end(`data: ${JSON.stringify(chunk(delta, null))}\n\ndata: ${JSON.stringify(chunk({}, write || auto ? 'tool_calls' : 'stop'))}\n\ndata: [DONE]\n\n`);
  } catch (error) {
    res.writeHead(500).end();
    console.error(error.message);
  }
});

await mkdir(`${home}/skills`, { recursive: true, mode: 0o700 });
await cp('/qa-skills/story-writing-v2', `${home}/skills/story-writing-v2`, { recursive: true });
await cp('/qa-a1/story-writing', `${home}/skills/story-writing`, { recursive: true });
await new Promise(resolve => fixture.listen(0, '127.0.0.1', resolve));
const child = spawn(process.execPath, ['/opt/harness/mnemon-entry.mjs'], { stdio: ['ignore', 'pipe', 'pipe'], env: {
  ...process.env, HARNESS_PUBLIC_URL: origin, HARNESS_BIND_HOST: '127.0.0.1', HARNESS_BOOTSTRAP_KEY: key + key,
  HARNESS_MODEL_KEY: 'offline-fixture', HARNESS_MODEL_URL: `http://127.0.0.1:${fixture.address().port}/v1`,
  HARNESS_MODELS: JSON.stringify([{ id: model, name: model, supportsTools: true, maxTokens: 6144 }]), HARNESS_PYTHON_ENV: 'false',
} });
const exit = once(child, 'exit');
let log = '';
for (const stream of [child.stdout, child.stderr]) stream.on('data', chunk => { log = (log + chunk).slice(-8000); });

async function waitFor(check, failure) {
  for (let i = 0; i < 100 && child.exitCode === null; i++) {
    if (await check()) return;
    await delay(250);
  }
  throw new Error(failure);
}
try {
  await waitFor(async () => (await fetch(bootstrap + '/healthz', { signal: AbortSignal.timeout(1000) }).catch(() => null))?.ok,
    'Isolated web Harness not ready');
  const auth = await fetch(`${bootstrap}/session?host=${new URL(origin).host}`, { headers: { authorization: `Bearer ${key}${key}` } });
  assert.equal(auth.status, 200, 'Isolated bootstrap failed');
  const headers = { origin, cookie: (await auth.json()).cookie.split(';')[0], 'content-type': 'application/json' };
  async function post(path, body) {
    const res = await fetch(origin + path, { method: 'POST', headers, body: JSON.stringify(body), signal: AbortSignal.timeout(15000) });
    assert.equal(res.status, 200, path);
    return res.json();
  }
  async function rpc(method, args) {
    const { result } = await post('/api/' + method, { type: 'client-request', rpcId: randomUUID(), method, payload: { args } });
    assert.equal(result?.ok, true, method + ': ' + JSON.stringify(result?.error));
    return result.value;
  }
  const plain = 'qa-story-web-plain-' + randomUUID(), story = 'qa-story-web-optin-' + randomUUID();
  const other = 'qa-story-web-neighbor-' + randomUUID();
  const fields = (sessionId, extra) => ({ request: { sessionId, ...extra } });
  await rpc('session/create', fields(plain, { cwd: workspace }));
  await rpc('session/create', fields(story, { cwd: workspace }));
  await rpc('session/create', fields(other, { cwd: workspace }));
  const memory = async (action, extra) => {
    const result = await post('/api/gateway-chat-memory/manage', { action, sessionId: plain, ...extra });
    assert.equal(result.ok, true, 'chat_memory ' + action);
    return result.value;
  };
  await memory('add', { text: 'A bronze clock is a synthetic test fact.', requestId: randomUUID() });
  const { revision } = await memory('revision');
  async function send(sessionId, type, text) {
    await rpc('session/prompt', fields(sessionId, { requestId: randomUUID(), mode: 'queue',
      content: [{ type: 'text', text: `${text} QA_STORY_SMOKE_${type}` }] }));
  }
  const isRunning = async sessionId => (await rpc('session/list', { _request: {} })).items.find(item => item.sessionId === sessionId)?.running;
  const completed = async (sessionId, type, calls = 1) => {
    try {
      await waitFor(async () => recorded.get(type)?.length === calls && (await isRunning(sessionId)) === false,
        'Synthetic web turn did not complete: ' + type);
    } catch (error) {
      const { asOfSeq } = await rpc('session/projections', fields(sessionId, {}));
      const page = await rpc('session/page', { request: { address: { kind: 'session', sessionId }, throughSeq: asOfSeq, maxMessages: 8 } });
      const last = (page.records ?? page.items ?? []).map(record => record.event).findLast(event => event?.type === 'turn/end');
      throw new Error(error.message + ' (' + JSON.stringify({ calls: recorded.get(type)?.length ?? 0,
        running: await isRunning(sessionId), end: last?.data.reason }) + ')');
    }
  };
  await send(plain, 'PLAIN', 'Reply briefly about the bronze clock.');
  await completed(plain, 'PLAIN');
  if (defaultV2) {
    await send(plain, 'AUTO', 'Write a short fictional scene about a lighthouse. Do not use any saved memory.');
    await completed(plain, 'AUTO', 2);
  }
  await send(story, 'WRITE', `/story-writing-v2 Create ${fileName} using the writing tool, then acknowledge.`);
  await waitFor(() => recorded.has('WRITE'), 'V2 web turn did not reach the fixture');
  assert.equal(await isRunning(story), true);
  await send(other, 'NEIGHBOR', 'Respond briefly without using a skill.');
  await completed(other, 'NEIGHBOR');
  await completed(story, 'WRITE', 2);
  await send(story, 'AFTER', 'Respond briefly without a skill after the completed V2 turn.');
  await completed(story, 'AFTER');
  await send(story, 'A1', '/story-writing Answer briefly.');
  await completed(story, 'A1');
  await send(story, 'CANCEL', '/story-writing-v2 Wait for cancellation.');
  await waitFor(() => recorded.has('CANCEL'), 'Cancellable V2 turn not started');
  await rpc('session/cancel', fields(story, {}));
  await completed(story, 'CANCEL');
  await send(story, 'AFTER_CANCEL', 'Respond briefly without a skill after cancellation.');
  await completed(story, 'AFTER_CANCEL');
  const tools = request => request.tools.map(tool => tool.function.name);
  const hasPoint = request => JSON.stringify(request.messages).includes('Volatile story checkpoint.');
  for (const type of ['PLAIN', 'NEIGHBOR', 'AFTER', 'A1', 'AFTER_CANCEL']) {
    const [call] = recorded.get(type);
    assert(tools(call).includes('chat_memory'), type);
    assert(!tools(call).includes('story_checkpoint') && !hasPoint(call), type);
  }
  const [before, after] = recorded.get('WRITE');
  const hasSkill = (request, name) => request.messages.some(({ content }) => {
    const blocks = typeof content === 'string' ? [content] : content?.map(block => block.text) ?? [];
    return blocks.some(text => text?.includes(`<skill_content name="${name}">`));
  });
  assert(hasSkill(recorded.get('A1')[0], 'story-writing'), 'A1 was not loaded');
  if (defaultV2) {
    const [initial, after] = recorded.get('AUTO');
    assert(!hasSkill(initial, 'story-writing-v2'), 'V2 was injected without a native skill invocation');
    assert(hasSkill(after, 'story-writing-v2'), 'The native skill tool did not load V2');
    assert(!hasSkill(after, 'story-writing') && !tools(after).includes('story_checkpoint') && !hasPoint(after));
  }
  assert(hasSkill(before, 'story-writing-v2'), 'V2 was not loaded');
  assert.equal(tools(before).includes('story_checkpoint'), expectCheckpoint);
  assert(!hasPoint(before));
  assert.equal(tools(after).includes('story_checkpoint'), expectCheckpoint);
  assert.equal(hasPoint(after), expectCheckpoint);
  assert.equal(tools(recorded.get('CANCEL')[0]).includes('story_checkpoint'), expectCheckpoint);
  assert(JSON.stringify(after.messages).includes(fileText.trim()));
  assert.equal(await readFile(`${workspace}/${fileName}`, 'utf8'), fileText);
  assert.equal((await memory('revision')).revision, revision);
  const { asOfSeq } = await rpc('session/projections', fields(story, {}));
  const stored = await rpc('session/page', { request: { address: { kind: 'session', sessionId: story }, throughSeq: asOfSeq, maxMessages: 30 } });
  assert(!JSON.stringify(stored).includes('"kind":"story-volatile-context"'), 'Temporary projection persisted');
  console.log(JSON.stringify({ webReady: true, chatMemory: true, memoryRevisionUnchanged: true, explicitOnly: true,
    privateCheckpointSent: expectCheckpoint, nativeWriteVerified: true, parallelIsolation: true, a1Excluded: true, cancelledTurnCleared: true,
    profileMode, projectionPersisted: false, ...(defaultV2 ? { modelCatalogV2: true, modelInvokedV2: true, legacyManual: true } : {}),
    syntheticModelCalls: [...recorded.values()].reduce((count, calls) => count + calls.length, 0) }));
} catch (error) {
  console.error(log);
  throw error;
} finally {
  fixture.close();
  fixture.closeAllConnections();
  if (child.exitCode === null) {
    child.kill('SIGTERM');
    const force = setTimeout(() => child.kill('SIGKILL'), 3000);
    await exit;
    clearTimeout(force);
  }
}
