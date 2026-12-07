import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import vm from 'node:vm';
import { join } from 'node:path';
import { patchInboxAdmission } from './patch-inbox-admission.mjs';

const stage = process.env.HARNESS_BACKEND_STAGE;
const entry = '@deepseek-ai/dsh-agent-loop/lib/index.js';
const tree = stage ? 'harness-022-rc4-candidate/node_modules' : 'harness-022-deps';
const bundle = await readFile(process.env.HARNESS_AGENT_LOOP_BUNDLE ?? new URL(`../../../artifacts/${tree}/${entry}`, import.meta.url), 'utf8');
const alphaInbox = bundle.includes('function foldInboxSplice(');
const patched = process.env.HARNESS_AGENT_LOOP_PATCHED
  ? await readFile(process.env.HARNESS_AGENT_LOOP_PATCHED,'utf8')
  : stage ? await readFile(join(stage,'overlay',entry),'utf8') : patchInboxAdmission(bundle);

function region(source, start, end) {
  const from = source.indexOf(start);
  const to = source.indexOf(end, from);
  assert.ok(from >= 0 && to > from, `missing extracted region: ${start}`);
  return source.slice(from, to);
}

// Run the actual packaged Agent, Inbox, and projection fold without providers,
// persistence adapters, network calls, or any existing session data.
function harness(source = patched) {
  const context = {
    inboxProjectionSchema: {},
    inboxStateSchema: {},
    createUserMessage: message => ({...message,id:'synthetic-auto'}),
    assembleContextFor: () => ({}),
    renderContextSections: () => [],
    joinContextSections: () => '',
    renderPrompt: () => '',
    errorChain: error => error.message,
    LlmError: class extends Error {},
    ToolActivationError: class extends Error {},
    ToolCallRecovery: class { observe() {} results() { return []; } },
    ToolStep: { capture: (runtime, agent) => runtime.capture(agent) },
  };
  const code = [
    alphaInbox ? region(source, 'function spliceQueue(', 'const inboxProjectionDefinition =') : '',
    region(source, 'const inboxProjectionDefinition =', '\n//#endregion'),
    region(source, 'function abortedCancelCause(', '/** Drives one session'),
    region(source, 'var ReactLoopAgent = class', '\n//#endregion'),
    ';({ ReactLoopAgent, ReactLoopInbox, inboxProjectionDefinition })',
  ].join('\n');
  const { ReactLoopAgent, ReactLoopInbox, inboxProjectionDefinition } = vm.runInNewContext(code, context);
  let state = inboxProjectionDefinition.init();
  const events = [];
  const notifications = [];
  const controller = new AbortController();
  const agent = Object.create(ReactLoopAgent.prototype);
  let disposed = 0;
  const toolSet = { dispose: () => { disposed++; } };
  const session = {
    append(type, data, intent = {}) {
      const event = { type, data, seq: events.length, ...intent };
      state = inboxProjectionDefinition.apply(state, event);
      events.push(event);
      return event;
    },
    snapshotEvents: () => [...events],
  };
  Object.assign(agent, {
    id: 'synthetic-inbox-admission', session,
    lifetimeSignal: new AbortController().signal,
    phase: { kind: 'running', turn: 0, step: 0, abort: controller, wakeRequested: false },
    model: { current: () => ({ provider: 'synthetic', model: 'synthetic' }) },
    runtimeContext: { project: () => undefined },
    ctx: { on: () => () => {} },
    dispatch: {
      emit: (type, payload) => { notifications.push({ type, ...payload }); },
      waterfall: async (_type, _payload, next) => next(),
      serial: async () => {},
    },
    loopCtx: {
      tools: { resolve: async () => toolSet, capture: () => ({}) },
      systemPrompt: { assemble: async () => ({}) },
    },
  });
  agent.inbox = new ReactLoopInbox(() => state, session, agent.dispatch);
  return {
    agent, events, notifications, controller, toolSet,
    disposed: () => disposed,
    ids: target => Array.from((state.queues ?? state)[target], message => message.id),
  };
}

const message = id => ({ id, source: { kind: 'user', rpcId: `rpc-${id}` }, content: [{ type: 'text', text: id }] });
if (stage || process.env.HARNESS_AGENT_LOOP_PATCHED) {
  test('disposed agents do not wake; cancel still aborts when continuation removal throws', () => {
    const {agent,controller} = harness();
    agent.lifetimeSignal = AbortSignal.abort();
    agent.phase.kind = 'idle';
    agent.gatewayDropPendingContinuation = () => { throw Error('synthetic observer failure'); };
    agent.wakeDriver();
    agent.phase.kind = 'running';
    assert.throws(() => agent.cancel({kind:'user'}), /observer failure/);
    assert.equal(controller.signal.aborted, true);
  });

  for (const [scenario,expected] of [['distinct',3],['repeated',2],['foreign',1],['tool',1]]) {
    test(`max-token continuation: ${scenario}`, async () => {
      const {agent} = harness();
      const observers = new Set();
      agent.ctx.on = (_,callback) => { observers.add(callback); return () => observers.delete(callback); };
      agent.model.current = () => ({provider:scenario==='foreign'?'other':'ollama-local', model:'synthetic'});
      agent.inbox.append('next-turn',message('human'));
      let calls=0;
      agent.step = async () => {
        assert.ok(++calls<=3);
        if (scenario==='tool') for (const cb of observers) cb(agent.session,{type:'tool/call',data:{turn:1}});
        agent.gatewayLastContinuationHint = {length:64,hash:scenario==='repeated'?'same':String(calls)};
        return {kind:'max-tokens'};
      };
      await agent.turn();
      assert.equal(calls,expected);
      assert.equal(observers.size,0);
    });
  }
}
function seed(h) {
  for (const id of ['s1', 's2']) h.agent.inbox.append('next-step', message(id));
  for (const id of ['q1', 'q2']) h.agent.inbox.append('next-turn', message(id));
}
function assertRestored(h) {
  assert.deepEqual(h.ids('next-step'), ['s1', 's2']);
  assert.deepEqual(h.ids('next-turn'), ['q1', 'q2']);
}

test('patch is idempotent, compiles, and fails closed on drift or partial application', () => {
  assert.equal(patchInboxAdmission(patched), patched);
  new vm.Script(patched.replace(/^import .*;\r?\n/gm, '').replace(/^export .*;\r?\n?/gm, ''));
  assert.throws(() => patchInboxAdmission(bundle + bundle), /Unexpected Harness/);
  assert.throws(() => patchInboxAdmission(bundle.replace('async preStep(target, position)', 'async preStepChanged(target, position)')), /Unexpected Harness/);
  assert.throws(() => patchInboxAdmission(patched.replace('if (decision.kind === "reject") restore();', '')), /Unexpected Harness/);
  assert.throws(() => patchInboxAdmission(patched.replace('this.inbox.claim(target, position.turn)', 'this.inbox.claimChanged(target, position.turn)')), /Unexpected Harness/);
});

if (alphaInbox) {
  test('alpha preserves queued input in place when assembling a proposed step fails', async () => {
    const h = harness();
    seed(h);
    h.agent.loopCtx.systemPrompt.assemble = async () => { throw new Error('fixture assembly failure'); };
    await assert.rejects(h.agent.preStep('next-turn', { turn:1, step:1 }), /fixture assembly failure/);
    assertRestored(h);
  });
  test('alpha does not requeue input explicitly discarded by cancellation', async () => {
    const h = harness();
    seed(h);
    h.agent.loopCtx.systemPrompt.assemble = async () => {
      h.agent.cancel({kind:'user'}, {keepInbox:false});
      return {};
    };
    await assert.rejects(h.agent.preStep('next-turn', { turn:1, step:1 }));
    assert.deepEqual(h.ids('next-step'), []);
    assert.deepEqual(h.ids('next-turn'), []);
  });
}

if (!alphaInbox) {
test('unpatched extracted preparation reproduces the lost claim', async () => {
  const h = harness(bundle);
  seed(h);
  h.agent.loopCtx.tools.resolve = async () => { throw new Error('synthetic resolve failure'); };
  await assert.rejects(h.agent.preStep('next-turn', { turn: 1, step: 1 }), /resolve failure/);
  assert.deepEqual(h.ids('next-step'), []);
  assert.deepEqual(h.ids('next-turn'), ['q2']);
});

test('tool resolution failure restores both original targets FIFO ahead of arrivals', async () => {
  const h = harness();
  seed(h);
  const gate = Promise.withResolvers();
  h.agent.loopCtx.tools.resolve = () => gate.promise;
  const preparation = h.agent.preStep('next-turn', { turn: 1, step: 1 });
  assert.deepEqual(h.ids('next-step'), []);
  assert.deepEqual(h.ids('next-turn'), ['q2']);
  h.agent.inbox.append('next-step', message('s3'));
  h.agent.inbox.append('next-turn', message('q3'));
  gate.reject(new Error('synthetic resolve failure'));
  await assert.rejects(preparation, /resolve failure/);
  assert.deepEqual(h.ids('next-step'), ['s1', 's2', 's3']);
  assert.deepEqual(h.ids('next-turn'), ['q1', 'q2', 'q3']);
});

test('assembly failure restores input and still disposes the resolved tool set once', async () => {
  const h = harness();
  seed(h);
  h.agent.loopCtx.systemPrompt.assemble = async () => { throw new Error('synthetic assembly failure'); };
  await assert.rejects(h.agent.preStep('next-turn', { turn: 1, step: 1 }), /assembly failure/);
  assertRestored(h);
  assert.equal(h.disposed(), 1);
});

test('pre-step rejection parks claims without an immediate retry or duplicate requeue', async () => {
  const h = harness();
  seed(h);
  h.agent.dispatch.waterfall = async () => {
    h.agent.inbox.prepend('next-step', message('s1'));
    return { kind: 'reject' };
  };
  assert.equal(await h.agent.turn(), false);
  assertRestored(h);
  assert.equal(h.disposed(), 1);
  assert.equal(h.events.at(-1).data.reason.kind, 'blocked');
  assert.equal(h.events.filter(event => event.type === 'step/start').length, 0);
});

for (const stage of ['resolve', 'assembly', 'pre-step']) {
  test(`cancellation during ${stage} restores unadmitted claims`, async () => {
    const h = harness();
    seed(h);
    const cancel = () => h.agent.cancel({ kind: 'user' }, { keepInbox: true });
    if (stage === 'resolve') h.agent.loopCtx.tools.resolve = async () => { cancel(); return h.toolSet; };
    if (stage === 'assembly') h.agent.loopCtx.systemPrompt.assemble = async () => { cancel(); return {}; };
    if (stage === 'pre-step') h.agent.dispatch.waterfall = async (_type, _payload, next) => { cancel(); return next(); };
    await assert.rejects(h.agent.preStep('next-turn', { turn: 1, step: 1 }));
    assertRestored(h);
    assert.equal(h.disposed(), 1);
  });
}

test('step-boundary failure does not claim or reorder queued turns', async () => {
  const h = harness();
  seed(h);
  h.agent.loopCtx.tools.resolve = async () => { throw new Error('synthetic resolve failure'); };
  await assert.rejects(h.agent.preStep('next-step', { turn: 1, step: 2 }), /resolve failure/);
  assertRestored(h);
});

test('rejected preparation skips logged identities and input already requeued to either target', async () => {
  const h = harness();
  seed(h);
  h.agent.dispatch.waterfall = async (_type, payload) => {
    h.agent.session.append('user/message', payload.messages[0], { surfaceOp: 'append' });
    h.agent.inbox.prepend('next-step', message('q1'));
    return { kind: 'reject' };
  };
  assert.equal(await h.agent.turn(), false);
  assert.deepEqual(h.ids('next-step'), ['s2', 'q1']);
  assert.deepEqual(h.ids('next-turn'), ['q2']);
  assert.equal(h.events.filter(event => event.type === 'user/message').length, 1);
});

test('errors after preStep enters remain outside this focused patch', async () => {
  const h = harness();
  seed(h);
  h.agent.step = async decision => {
    for (const input of decision.messages) h.agent.session.append('user/message', input, { surfaceOp: 'append' });
    throw new Error('synthetic tool failure');
  };
  await assert.rejects(h.agent.turn(), /tool failure/);
  assert.deepEqual(h.ids('next-step'), []);
  assert.deepEqual(h.ids('next-turn'), ['q2']);
});

test('successful admission preserves normal loop behavior and does not restore claims', async () => {
  const h = harness();
  h.agent.inbox.append('next-turn', message('q1'));
  h.agent.step = async decision => {
    for (const input of decision.messages) h.agent.session.append('user/message', input, { surfaceOp: 'append' });
    return { kind: 'completed' };
  };
  assert.equal(await h.agent.turn(), false);
  assert.deepEqual(h.ids('next-step'), []);
  assert.deepEqual(h.ids('next-turn'), []);
  assert.equal(h.disposed(), 1);
});

test('cancelled driver parks restored input without auto-resuming', async () => {
  const h = harness();
  seed(h);
  let wakes = 0;
  h.agent.wakeDriver = () => { wakes++; };
  h.agent.loopCtx.tools.resolve = async () => {
    h.agent.cancel({ kind: 'user' }, { keepInbox: true });
    return h.toolSet;
  };
  await h.agent.kick();
  assertRestored(h);
  assert.equal(h.agent.status, 'idle');
  assert.equal(wakes, 0);
  assert.equal(h.events.filter(event => event.type === 'turn/start').length, 1);
  assert.equal(h.events.at(-1).data.reason.kind, 'aborted');
});

test('missing model and claim notification failures also recover input', async () => {
  for (const stage of ['model', 'claim']) {
    const h = harness();
    seed(h);
    if (stage === 'model') h.agent.model.current = () => undefined;
    else h.agent.dispatch.emit = type => { if (type === 'agent/inbox/claimed') throw new Error('synthetic claim failure'); };
    await assert.rejects(h.agent.preStep('next-turn', { turn: 1, step: 1 }));
    assertRestored(h);
  }
});
}
