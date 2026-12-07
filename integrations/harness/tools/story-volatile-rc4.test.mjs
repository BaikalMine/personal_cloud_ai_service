import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { cp, mkdtemp, mkdir, readFile, readdir, realpath, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { registerHooks } from 'node:module';
import test from 'node:test';
import { patchAgentLoop } from '../story-m1/patch-agent-loop.mjs';
import { createStoryFileVerifier, registerStoryCheckpoint } from '../story-m1/checkpoint.mjs';
import { registerPreciseEditTool } from '../ui/precise-edit-tool.mjs';

const root = new URL('../../../artifacts/harness-022-rc4-candidate/', import.meta.url);
const manifest = new URL('package.json', root);
const loop = new URL('node_modules/@deepseek-ai/dsh-agent-loop/lib/index.js', root);
const harness = new URL('../', import.meta.url);
const filesystemSkills = new URL('node_modules/@deepseek-ai/dsh-skill-filesystem/lib/index.js', root);
const referenceModule = new URL('ui/skill-references.mjs', harness);
const marker = 'SYNTHETIC_STORY_DISPATCH_ONLY';
const modules = registerHooks({
  resolve(specifier, context, next) {
    if (specifier === 'koffi' && process.platform === 'win32' && process.env.HARNESS_STORY_HOST_KOFFI &&
        context.parentURL?.startsWith(root.href)) return next(pathToFileURL(process.env.HARNESS_STORY_HOST_KOFFI).href, context);
    return next(specifier, context.parentURL?.startsWith(harness.href) && specifier.startsWith('@deepseek-ai/')
      ? { ...context, parentURL: manifest.href } : context);
  },
  load(url, context, next) {
    if (url === loop.href) return { ...next(url, context), source: patchAgentLoop(readFileSync(loop, 'utf8')) };
    if (url === filesystemSkills.href) {
      const source = readFileSync(filesystemSkills, 'utf8');
      const anchor = 'content: parsed.content\n\t\t};';
      assert.equal(source.split(anchor).length, 2);
      return { ...next(url, context), source:
        `import {loadStoryReferences} from ${JSON.stringify(referenceModule.href)};\n` +
        source.replace(anchor, 'content: await loadStoryReferences(parsed.name, locator.directory, parsed.content, options.signal)\n\t\t};') };
    }
    return next(url, context);
  },
});
const { Context } = await import('@deepseek-ai/cordis');
const { AgentRegistry } = await import('@deepseek-ai/dsh-agent');
const { AgentLoop } = await import('@deepseek-ai/dsh-agent-loop');
const { LlmRuntime, LlmAdapter, createUserMessage } = await import('@deepseek-ai/dsh-llm');
const { SessionStore } = await import('@deepseek-ai/dsh-session');
const { SessionProjectionRegistry } = await import('@deepseek-ai/dsh-session-projection');
const { SystemPrompt } = await import('@deepseek-ai/dsh-system-prompt');
const { ToolRuntime } = await import('@deepseek-ai/dsh-tools');
const { NativeToolExecutor } = await import('@deepseek-ai/dsh-tool-executor-native');
const { BasicCompactionEngine } = await import('@deepseek-ai/dsh-compaction-basic');
const { TokenMeter } = await import('@deepseek-ai/dsh-token-meter');
const { LocalFileSystem } = await import('@deepseek-ai/dsh-fs-local');
const { WorkingDirectoryService } = await import('@deepseek-ai/dsh-working-directory');
const ToolFS = await import('@deepseek-ai/dsh-tool-fs');
const ObservationPolicy = await import('@deepseek-ai/dsh-fs-observation-policy');
const Persistence = await import('@deepseek-ai/dsh-session-persistence-jsonl');
const { SkillRegistry } = await import('@deepseek-ai/dsh-skill');
const SkillFilesystem = await import('@deepseek-ai/dsh-skill-filesystem');
const ToolSkill = await import('@deepseek-ai/dsh-tool-skill');

test('rc.4 sends private context via the prepared adapter call without appending a session event', async t => {
  const ctx = new Context(), handles = [], calls = [];
  t.after(async () => {
    for (const handle of handles.reverse()) await handle.dispose();
    await ctx.fiber.dispose();
  });
  new SystemPrompt(ctx, {});
  new SessionStore(ctx);
  await ctx.plugin(SessionProjectionRegistry);
  await ctx.plugin(AgentRegistry);
  new ToolRuntime(ctx).setExecutor(new NativeToolExecutor(ctx, {}));
  const llm = new LlmRuntime(ctx);
  class Adapter extends LlmAdapter {
    async *stream(request) {
      calls.push(request);
      yield { type: 'text-delta', index: 0, text: 'Synthetic reply' };
      yield { type: 'finish', reason: { kind: 'stop' } };
    }
  }
  llm.registerAdapter(['ollama-local'], new Adapter());
  await ctx.plugin(AgentLoop, { agents: [] });
  async function open(sessionId) {
    const handle = await ctx.agents.create({ sessionId, agentOptions: { provider: 'ollama-local', model: 'synthetic' } });
    handles.push(handle);
    return handle.agent;
  }
  async function run(agent, text) {
    const before = calls.length;
    agent.followup(createUserMessage({ source: { kind: 'user' }, content: [{ type: 'text', text }] }));
    await agent.whenIdle();
    assert.equal(calls.length, before + 1);
    assert.equal(calls.at(-1).sessionId, agent.session.id);
    assert.doesNotMatch(JSON.stringify(agent.session.snapshotEvents()), new RegExp(marker));
    return calls.at(-1).messages;
  }
  const own = await open('synthetic-m1-own'), other = await open('synthetic-m1-other');
  let active = true;
  own.ctx.on('agent/story-volatile-context', () => active ? marker : undefined);
  own.ctx.on('session/event', (session, event) => {
    if (session === own.session && event.type === 'turn/end') active = false;
  });
  const first = await run(own, 'Original user message');
  assert.equal(first.at(-2).content[0].text, 'Original user message');
  assert.equal(first.at(-1).source.kind, 'story-volatile-context');
  assert.equal(first.at(-1).content[0].text, marker);
  assert.equal(first.at(-1).role, 'user');
  assert.doesNotMatch(JSON.stringify(await run(other, 'Separate chat')), new RegExp(marker));
  assert.doesNotMatch(JSON.stringify(await run(own, 'Next turn')), new RegExp(marker));
});

const captured = request => request.messages.filter(message => message.source?.kind === 'story-volatile-context');
const toolCall = (id, name, args) => {
  const argumentsText = JSON.stringify(args);
  return [
    { type: 'block-start', index: 0, blockType: 'tool-call' },
    { type: 'tool-call-delta', index: 0, id, name, argumentsDelta: argumentsText },
    { type: 'block-end', index: 0, block: { type: 'tool-call', id, name, arguments: argumentsText } },
    { type: 'finish', reason: { kind: 'tool-calls' } },
  ];
};
const say = text => [{ type: 'text-delta', index: 0, text }, { type: 'finish', reason: { kind: 'stop' } }];
const checkpoint = (id, action = 'capture') => toolCall(id, 'story_checkpoint', { action });

async function profile(t, script, { skills = false } = {}) {
  const home = await realpath(await mkdtemp(join(tmpdir(), 'story-rc4-qa-'))), workspace = join(home, 'workspace');
  const journal = join(home, 'sessions');
  await mkdir(workspace);
  const ctx = new Context(), handles = [], requests = [], summaries = [];
  t.after(async () => {
    try {
      for (const handle of handles.reverse()) await handle.dispose();
      await ctx.fiber.dispose();
    } finally { await rm(home, { recursive: true, force: true }); }
  });
  new SystemPrompt(ctx, {});
  new SessionStore(ctx);
  await ctx.plugin(SessionProjectionRegistry);
  await ctx.plugin(AgentRegistry);
  await ctx.plugin(Persistence, { root: journal, compression: 'none' });
  await ctx.plugin(TokenMeter);
  new LocalFileSystem(ctx, { cwd: workspace, diffBasisMaxBytes: 2 << 20 });
  await ctx.plugin(WorkingDirectoryService, { defaultDirectory: workspace });
  new ToolRuntime(ctx).setExecutor(new NativeToolExecutor(ctx));
  await ctx.plugin(ObservationPolicy);
  await ctx.plugin(ToolFS, { readImage: false, applyPatch: false });
  await registerPreciseEditTool(ctx, { root: workspace, archive: join(home, 'versions') });
  const llm = new LlmRuntime(ctx);
  class Adapter extends LlmAdapter {
    async resolveModel(provider, id) { return { provider, id, name: id, context: { contextWindow: 32768 } }; }
    async *stream(request) {
      if (request.purpose === 'compaction') {
        summaries.push(request);
        yield* say('The authorized story work is in progress.');
      } else {
        requests.push(request);
        assert(requests.length < 20, 'script must not loop');
        yield* await script(request, requests.length, workspace);
      }
    }
  }
  llm.registerAdapter(['ollama-local'], new Adapter());
  const compact = new BasicCompactionEngine(ctx, { auto: false, headroomTokens: 1024 });
  await ctx.plugin(AgentLoop, { agents: [] });
  if (skills) {
    const directory = join(home, 'skills');
    const inbox = new URL('../../../artifacts/story-m1-inbox/', import.meta.url);
    await cp(new URL('A1/story-writing/', inbox), join(directory, 'story-writing'), { recursive: true });
    await cp(new URL('B-v2/story-writing-v2/', inbox), join(directory, 'story-writing-v2'), { recursive: true });
    await ctx.plugin(SkillRegistry);
    await ctx.plugin(SkillFilesystem, { includeDefaultRoots: false, customSkillDirs: [directory], watch: false });
    await ctx.plugin(ToolSkill);
  }
  await registerStoryCheckpoint(ctx, {
    verifyFile: createStoryFileVerifier(ctx, workspace),
    hasCapacity: session => {
      const { contextWindow } = session.requestContext() ?? {};
      const header = session.requestHeader();
      return Number.isFinite(contextWindow) && ctx.tokenMeter.measure(session, header).totalTokens + header.config.maxTokens + 832 < contextWindow;
    },
  });
  async function open(id, meta = {}) {
    const handle = await ctx.agents.create({
      sessionId: id, meta: { cwd: workspace, ...meta },
      agentOptions: { provider: 'ollama-local', model: 'synthetic', maxTokens: 1024 },
    });
    handles.push(handle);
    return handle.agent;
  }
  async function run(agent, text, expected = 'completed') {
    agent.followup(createUserMessage({ source: { kind: 'user' }, content: [{ type: 'text', text }] }));
    await agent.whenIdle();
    const end = agent.session.snapshotEvents().findLast(event => event.type === 'turn/end');
    assert.equal(end?.data.reason.kind, expected, JSON.stringify(end?.data.reason));
    await ctx.sessions.flush(agent.session);
  }
  async function noPersistedCheckpoint() {
    let count = 0;
    for (const name of await readdir(journal, { recursive: true })) {
      if (!name.endsWith('.jsonl')) continue;
      count++;
      assert.doesNotMatch(await readFile(join(journal, name), 'utf8'), /Volatile story checkpoint|story-volatile-context/);
    }
    assert(count > 0, 'test must inspect actual persisted JSONL logs');
  }
  return { open, run, workspace, summaries, requests, compact, noPersistedCheckpoint, ctx };
}

function compactAfterCapture(agent, engine, count, callIds = ['qa-capture', 'qa-status']) {
  let reduced = 0;
  const trigger = async ({ signal }, next) => {
    const done = agent.session.snapshotEvents().filter(event => event.type === 'tool/result' &&
      callIds.includes(event.data.message.toolCallId) && agent.session.surface.nodes.includes(event.seq));
    if (done.length && reduced < count) {
      const last = done.at(-1);
      const first = agent.session.surface.nodes.find(seq => {
        const event = agent.session.eventAt(seq);
        return event.type === 'user/message' && event.data.source?.kind !== 'runtime-context';
      });
      if (first !== undefined) {
        await engine.compactRegion(first, last.seq, agent, signal);
        reduced++;
      }
    }
    return next();
  };
  agent.ctx.on('agent/pre-step', trigger);
  return () => reduced;
}

test('T12a SDK: a verified write checkpoint crosses two real rc.4 compactions without entering the journal', async t => {
  const tail = 'He folded the note in two.';
  const part = 'The lighthouse keeper read the note. '.repeat(28) + tail + '\n';
  const f = await profile(t, (_request, step) => {
    if (step === 1) return toolCall('qa-write', 'write', { file_path: 'ch11.md', content: part });
    if (step === 2) return checkpoint('qa-capture');
    if (step === 3) return checkpoint('qa-status', 'status');
    return say('The lamp hissed in the silence.');
  });
  const agent = await f.open('synthetic-t12a');
  const reductions = compactAfterCapture(agent, f.compact, 2);
  await f.run(agent, '/story-writing-v2 ' + 'Write the opening without opening the box. '.repeat(16));
  assert.equal(reductions(), 2);
  const receipt = agent.session.snapshotEvents().find(event => event.type === 'tool/result' && event.data.message.toolCallId === 'qa-capture');
  assert.deepEqual(JSON.parse(receipt.data.message.content[0].text), { status: 'captured', evidence: 'file_write' });
  assert.equal(f.summaries.length, 2);
  assert.equal(f.summaries.flatMap(captured).length, 0);
  assert.equal(f.requests.length, 4);
  for (const request of f.requests.slice(2)) {
    const checkpoints = captured(request);
    assert.equal(checkpoints.length, 1);
    assert.match(checkpoints[0].content[0].text, /He folded the note in two\./);
    assert.doesNotMatch(JSON.stringify(request.messages.filter(message => !checkpoints.includes(message))), /He folded the note in two\./);
  }
  assert.equal(await readFile(join(f.workspace, 'ch11.md'), 'utf8'), part);
  await f.run(await f.open('synthetic-neighbor'), 'Separate session.');
  await f.run(agent, 'A new turn.');
  assert.deepEqual(f.requests.slice(-2).map(request => captured(request).length), [0, 0]);
  assert(!f.requests.at(-1).tools?.some(tool => tool.name === 'story_checkpoint'));
  await f.noPersistedCheckpoint();
});

test('T12b SDK: a confirmed precise edit survives compaction; a failed edit does not advance it', async t => {
  const source = 'Unchanged test header.\r\nHe held the door.\r\n\r\nLida pull the letter out.\r\n';
  const firstEdit = 'He held the door with his elbow.';
  const f = await profile(t, (_request, step, workspace) => {
    const target = join(workspace, 'chapter.md');
    if (step === 1) return toolCall('qa-read', 'read', { file_path: target });
    if (step === 2) return toolCall('qa-edit-1', 'edit_precise', { file_path: target, edits: [{ old_text: 'He held the door.', new_text: firstEdit }] });
    if (step === 3) return checkpoint('qa-capture');
    if (step === 4) return toolCall('qa-edit-fail', 'edit_precise', { file_path: target, edits: [{ old_text: 'missing', new_text: 'must never appear' }] });
    if (step === 5) return checkpoint('qa-failed-capture');
    if (step === 6) return toolCall('qa-edit-2', 'edit_precise', { file_path: target, edits: [{ old_text: 'Lida pull', new_text: 'Lida pulled' }] });
    return say('Applied the two authorized changes.');
  });
  await writeFile(join(f.workspace, 'chapter.md'), source);
  const agent = await f.open('synthetic-t12b');
  const reductions = compactAfterCapture(agent, f.compact, 1);
  await f.run(agent, '/story-writing-v2 ' + 'Only fix agreement and add how the door was held. '.repeat(16));
  assert.equal(reductions(), 1);
  const receipt = agent.session.snapshotEvents().find(event => event.type === 'tool/result' && event.data.message.toolCallId === 'qa-capture');
  const editReceipt = agent.session.snapshotEvents().find(event => event.type === 'tool/result' && event.data.message.toolCallId === 'qa-edit-1');
  assert.deepEqual(JSON.parse(receipt.data.message.content[0].text), { status: 'captured', evidence: 'file_edit' },
    JSON.stringify(editReceipt?.data.message.content));
  assert.equal(f.requests.length, 7);
  assert.match(captured(f.requests[3])[0]?.content[0]?.text ?? '', /He held the door with his elbow\./);
  assert.equal(captured(f.requests[3])[0].content[0].text, captured(f.requests[5])[0].content[0].text);
  assert.match(JSON.stringify(f.requests[5].messages), /no_new_evidence/);
  assert.equal(await readFile(join(f.workspace, 'chapter.md'), 'utf8'), source.replace('He held the door.', firstEdit).replace('Lida pull', 'Lida pulled'));
  await f.noPersistedCheckpoint();
});

test('file write promotes a verified checkpoint after compaction even without capture', async t => {
  const tail = 'He folded the note without opening the box.';
  const part = 'The lighthouse keeper read the note. '.repeat(30) + tail + '\n';
  const f = await profile(t, (_request, step) => step === 1
    ? toolCall('qa-auto-write', 'write', { file_path: 'automatic.md', content: part })
    : say('The lamp flickered on the wall.'));
  const agent = await f.open('synthetic-m1-automatic');
  const reductions = compactAfterCapture(agent, f.compact, 1, ['qa-auto-write']);
  await f.run(agent, '/story-writing-v2 ' + 'Complete the first block and pause at the unopened box. '.repeat(16));
  assert.equal(reductions(), 1);
  assert.equal(f.requests.length, 2);
  const checkpoint = captured(f.requests[1]);
  assert.equal(checkpoint.length, 1);
  assert(checkpoint[0].content[0].text.includes(tail));
  assert(!JSON.stringify(f.requests[1].messages.filter(message => message !== checkpoint[0])).includes(tail));
  assert(!agent.session.snapshotEvents().some(event => event.type === 'tool/call' && event.data.name === 'story_checkpoint'));
  await f.noPersistedCheckpoint();
});

test('rc.4 discovers both skills, advertises only V1, and activates V2 only by the human gesture', async t => {
  const f = await profile(t, () => say('Synthetic reply.'), { skills: true });
  const catalog = await f.ctx.skills.snapshot({ cwd: f.workspace, signal: AbortSignal.timeout(5000) });
  assert.equal(catalog.complete, true);
  assert.deepEqual(catalog.skills.map(skill => [skill.name, skill.invocation.modelInvocable, skill.invocation.userInvocable]).sort(),
    [['story-writing', true, true], ['story-writing-v2', false, true]]);
  await f.run(await f.open('synthetic-skill-default'), 'Continue the story.');
  const ordinary = f.requests[0].messages;
  assert(!f.requests[0].tools?.some(tool => tool.name === 'story_checkpoint'));
  assert.deepEqual(ordinary.find(message => message.source.kind === 'skill-catalog').source.entries.map(entry => entry.name), ['story-writing']);
  assert.doesNotMatch(JSON.stringify(ordinary), /story-writing-v2/);
  await f.run(await f.open('synthetic-skill-explicit'), '/story-writing-v2 Continue the story.');
  const explicit = f.requests[1].messages;
  const v2 = explicit.find(message => message.source.kind === 'skill-invocation' && message.source.name === 'story-writing-v2');
  const v2Text = v2?.content[0].text ?? '';
  assert.match(v2Text, /<skill_content/);
  assert(f.requests[1].tools?.some(tool => tool.name === 'story_checkpoint'));
  assert.doesNotMatch(v2Text, /## Reference loading receipt|## Loaded reference:|SKILL\.original\.md/);
  assert.deepEqual(explicit.find(message => message.source.kind === 'skill-catalog').source.entries.map(entry => entry.name), ['story-writing']);
  await f.run(await f.open('synthetic-skill-v1'), '/story-writing Continue the story.');
  assert(!f.requests[2].tools?.some(tool => tool.name === 'story_checkpoint'));
  const v1Text = f.requests[2].messages.find(message => message.source.kind === 'skill-invocation' &&
    message.source.name === 'story-writing')?.content[0].text ?? '';
  const receipt = JSON.parse(v1Text.split('\n').find(line => line.startsWith('{"complete":true,"totalBytes":')));
  t.diagnostic(JSON.stringify({ A1: { requestBytes: Buffer.byteLength(v1Text),
    referenceBytes: receipt.files.reduce((bytes, ref) => bytes + ref.bytes, 0), resources: receipt.files.map(ref => ref.file) },
  B: { requestBytes: Buffer.byteLength(v2Text), referenceBytes: 0, resources: [] } }));
});

test('a human memory opt-out prevents creation and use of a checkpoint', async t => {
  const f = await profile(t, (_request, step) => {
    if (step === 1) return toolCall('qa-write', 'write', { file_path: 'ch11.md', content: 'A finished fictional paragraph.\n' });
    return say('Synthetic reply.');
  });
  const agent = await f.open('synthetic-m1-optout');
  await f.run(agent, '/story-writing-v2 /no-memory Write one paragraph.');
  assert(f.requests.every(request => !request.tools?.some(tool => tool.name === 'story_checkpoint')));
  assert.equal(f.requests.flatMap(captured).length, 0);
  await f.noPersistedCheckpoint();
});

test('cancel clears the checkpoint even when another human turn follows immediately', async t => {
  let agent;
  const f = await profile(t, (_request, step) => {
    if (step === 1) return toolCall('qa-write', 'write', { file_path: 'ch11.md', content: 'A completed paragraph about the lighthouse.\n' });
    if (step === 2) return checkpoint('qa-capture');
    if (step === 3) agent.cancel({ kind: 'user' });
    return say('Synthetic reply.');
  });
  agent = await f.open('synthetic-m1-cancel');
  await f.run(agent, '/story-writing-v2 Write then stop.', 'aborted');
  assert.equal(captured(f.requests[2]).length, 1);
  await f.run(agent, 'A different task.');
  assert.equal(captured(f.requests[3]).length, 0);
  await f.noPersistedCheckpoint();
});

test('a file changed outside the active edit is removed from subsequent checkpoint requests', async t => {
  const f = await profile(t, async (_request, step, workspace) => {
    if (step === 1) return toolCall('qa-write', 'write', { file_path: 'ch11.md', content: 'The story stopped at the closed door.\n' });
    if (step === 2) {
      await writeFile(join(workspace, 'ch11.md'), 'A different revision supplied outside the agent.\n');
      return checkpoint('qa-status', 'status');
    }
    return say('Synthetic reply.');
  });
  await f.run(await f.open('synthetic-m1-external-change'), '/story-writing-v2 Write the opening.');
  assert.equal(captured(f.requests[1]).length, 1);
  assert.equal(captured(f.requests[2]).length, 0);
  await f.noPersistedCheckpoint();
});

test.after(() => modules.deregister());
