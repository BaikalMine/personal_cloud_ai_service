import { createHash, randomUUID } from 'node:crypto';
import { mkdir, readFile, rmdir, unlink } from 'node:fs/promises';
import { request } from 'node:http';
import { networkInterfaces } from 'node:os';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';

const [action, savedId] = process.argv.slice(2);
if (!['catalog', 'live', 'persisted'].includes(action)) throw new Error('Specify catalog, live or persisted');
const model = 'huihui_ai/gemma-4-abliterated:31b';
const skillSha = '0d6983a7012136dcb459ec3686b6b526feb0be40a1040fca83e70dc06106d45f';
const origin = new URL(process.env.HARNESS_PUBLIC_URL);
const allowedOrigin = origin.origin === 'http://127.0.0.1:3190' || origin.origin === 'https://ai.neurodock.ru';
const storyActive = ['admin-v2', 'isolated-v2'].includes(process.env.HARNESS_STORY_M1);
if (!allowedOrigin || process.env.HARNESS_USER_MODE === 'true' || process.env.HARNESS_TENANT_KEY ||
    process.env.HARNESS_MODEL_URL !== 'http://gateway-harness:8090/internal/harness/v1') throw new Error('Not the intended Harness');
if (!storyActive && action === 'live') throw new Error('Story opt-in is inactive');
const host = process.env.HARNESS_BIND_HOST ?? Object.values(networkInterfaces()).flat().find(x => x.family === 'IPv4' && !x.internal)?.address;
if (!host) throw new Error('Missing Harness interface');
const sessionId = savedId ?? 'qa-story-m1-' + randomUUID();
if (!/^qa-story-m1-[a-f0-9-]{36}$/u.test(sessionId) || (savedId && action !== 'persisted')) throw new Error('Not a synthetic session');
const must = (condition, message) => { if (!condition) throw new Error(message); };

const auth = await fetch(`http://${host}:3082/session?host=${encodeURIComponent(origin.host)}`, {
  headers: { authorization: `Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}` }, signal: AbortSignal.timeout(8000),
});
must(auth.ok, 'Native bootstrap failed');
const cookie = (await auth.json()).cookie.split(';')[0];
const call = (method, args) => new Promise((resolve, reject) => {
  const req = request({ hostname: host, port: 3080, path: `/api/${method}`, method: 'POST', headers: {
    host: origin.host, origin: origin.origin, cookie, 'content-type': 'application/json',
  } }, res => {
    let data = '';
    res.setEncoding('utf8');
    res.on('data', chunk => { data += chunk; if (data.length > 8 * 1024 * 1024) req.destroy(new Error('RPC size limit')); });
    res.on('error', reject);
    res.on('end', () => {
      try {
        const { result } = JSON.parse(data);
        must(res.statusCode === 200 && result?.ok, `RPC rejected: ${method}`);
        resolve(result.value);
      } catch { reject(new Error(`RPC failed: ${method}`)); }
    });
  });
  req.setTimeout(12000, () => req.destroy(new Error(`RPC timeout: ${method}`)));
  req.on('error', reject);
  req.end(JSON.stringify({ type: 'client-request', rpcId: randomUUID(), method, payload: { args } }));
});
const fields = extra => ({ request: { sessionId, ...extra } });
const workspace = '/workspace';
const temp = join(workspace, '.' + sessionId);
const dataFile = join(temp, 'm1-proof.md');
const secretProof = 'M1_SYNTHETIC_END_7FF1';
const listing = () => call('session/list', { _request: {} });
const events = async () => {
  const { asOfSeq } = await call('session/projections', fields({}));
  const page = await call('session/page', { request: { address: { kind: 'session', sessionId }, throughSeq: asOfSeq, maxMessages: 40 } });
  return (page.records ?? page.items ?? []).map(record => record.event).filter(Boolean);
};
async function skillCatalog() {
  const { skills } = await call('skills/list', fields({}));
  const original = skills.some(item => item.name === 'story-writing');
  const v2 = skills.find(item => item.name === 'story-writing-v2');
  if (!storyActive) { must(!v2, 'V2 still present after rollback'); return { original, v2: false }; }
  must(v2 && v2.path === process.env.DSH_HOME + '/skills/story-writing-v2/SKILL.md' && v2.modelInvocable === false,
    'Wrong V2 skill catalog entry');
  if (origin.protocol === 'https:') must(original, 'Original story-writing missing');
  const content = await readFile(v2.path);
  must(createHash('sha256').update(content).digest('hex') === skillSha, 'Wrong installed skill bytes');
  return { original, v2: true, body: content.toString('utf8').split(/\r?\n---\r?\n/u)[1].trim() };
}

if (action === 'persisted') {
  must(savedId, 'Specify the synthetic session ID to verify');
  const state = await skillCatalog();
  const prior = await events();
  must(prior.some(event => event.type === 'turn/end' && event.data.reason?.kind === 'completed'), 'Synthetic session was not preserved');
  console.log(JSON.stringify({ sessionId, persisted: true, catalogV2: state.v2, original: state.original }));
} else {
  const preflight = await listing();
  if (action === 'live') must(!preflight.items.some(item => item.running), 'Harness is active; no job submitted');
  const cwd = action === 'live' ? temp : workspace;
  if (action === 'live') await mkdir(temp, { mode: 0o700 });
  let inProgress = false;
  try {
    await call('session/create', fields({ cwd }));
    await call('session/rename', fields({ title: 'QA: Story M1 synthetic' }));
    const state = await skillCatalog();
    if (action === 'catalog') console.log(JSON.stringify({ sessionId, authenticated: true, catalogV2: state.v2, original: state.original }));
    else {
      await call('session/selectModel', fields({ provider: 'ollama-local', model }));
      async function turn(text) {
        const { asOfSeq } = await call('session/projections', fields({}));
        await call('session/prompt', fields({ requestId: randomUUID(), mode: 'queue', content: [{ type: 'text', text }] }));
        inProgress = true;
        for (let tick = 0; tick < 160; tick++) {
          await delay(1000);
          const row = (await listing()).items.find(item => item.sessionId === sessionId);
          if (!row || row.running || row.blank) continue;
          const current = (await events()).filter(event => event.seq > asOfSeq);
          const ending = current.findLast(event => event.type === 'turn/end');
          if (!ending) continue;
          inProgress = false;
          must(ending.data.reason?.kind === 'completed', `Synthetic turn did not complete: ${ending.data.reason?.kind}`);
          const result = current.findLast(event => event.type === 'assistant/message')?.data.message;
          must(result?.source?.provider === 'ollama-local' && result.source.model === model, 'Wrong synthetic response provider/model');
          return current;
        }
        throw new Error('Synthetic turn timed out');
      }
      const checkPlain = rows => {
        const headers = rows.filter(event => event.type === 'request/header');
        must(headers.length && headers.every(row => !JSON.stringify(row.data.header.tools).includes('story_checkpoint')),
          'Ordinary request tools were unavailable or expose story_checkpoint');
      };
      const v2 = await turn(`/story-writing-v2 Это синтетическая QA-проверка. Вызови write и создай m1-proof.md в текущей папке, запиши ровно одну строку: ${secretProof}. Затем вызови story_checkpoint с action capture после результата записи. После ответа инструмента напиши только QA OK. Не читай других файлов.`);
      const sourceText = v2.find(event => event.type === 'user/message' && event.data.source?.kind === 'skill-invocation' &&
        event.data.source?.name === 'story-writing-v2')?.data.content?.map(block => block.text ?? '').join('');
      must(sourceText?.includes(state.body), 'V2 invocation did not load the verified skill text');
      must(v2.some(event => event.type === 'request/header' && JSON.stringify(event.data.header.tools).includes('story_checkpoint')), 'V2 did not advertise M1');
      const capture = v2.find(event => event.type === 'tool/call' && event.data.name === 'story_checkpoint' && /"capture"/u.test(event.data.arguments));
      const receipt = v2.find(event => event.type === 'tool/result' && event.data.message.toolCallId === capture?.data.callId)?.data.message;
      const parsed = receipt && !receipt.isError ? JSON.parse(receipt.content[0].text) : null;
      must(parsed?.status === 'captured' && parsed.evidence === 'file_write', 'Gemma did not capture a verified file write');
      must((await readFile(dataFile, 'utf8')).trim() === secretProof, 'Synthetic file contents did not match');
      must(!JSON.stringify(v2).includes('"kind":"story-volatile-context"'), 'Private projection entered the session journal');
      checkPlain(await turn('Обычный синтетический тест без скилла. Просто ответь: QA PLAIN. Не вызывай инструменты.'));
      if (state.original) {
        const legacy = await turn('/story-writing Синтетическая проверка. Ответь одной короткой фразой о маяке. Не вызывай инструменты.');
        must(legacy.some(event => event.type === 'user/message' && event.data.source?.kind === 'skill-invocation' &&
          event.data.source?.name === 'story-writing'), 'Original story-writing was not loaded');
        must(legacy.filter(event => event.type === 'request/header').every(event => !JSON.stringify(event.data.header.tools).includes('story_checkpoint')),
          'Original story-writing exposes M1');
      }
      console.log(JSON.stringify({ sessionId, authenticated: true, catalogV2: true, original: state.original, skillSha,
        model, provider: 'ollama-local', capture: 'file_write', plainToolAbsent: true, projectionPersisted: false }));
    }
  } finally {
    if (inProgress) await call('session/cancel', fields({})).catch(() => {});
    if (action === 'live') {
      await unlink(dataFile).catch(error => { if (error.code !== 'ENOENT') throw error; });
      await rmdir(temp);
    }
  }
}
