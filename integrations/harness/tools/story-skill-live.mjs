import { createHash, randomUUID } from 'node:crypto';
import { realpathSync, statSync } from 'node:fs';
import { mkdir, readFile, realpath, stat, symlink, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { dirname, resolve, sep } from 'node:path';
import { pathToFileURL } from 'node:url';
import { modelPolicy } from '/opt/harness/model-policy.mjs';
import { createHarnessLease, taskEndpoint } from '/qa-tools/task-lease.mjs';
import { createGPUHandoff } from '/qa-tools/gpu-handoff.mjs';
import { registerCompactionCalls } from '/qa-tools/compaction-calls.mjs';

const [caseId, arm, modelId] = process.argv.slice(2);
const compactionCase = caseId === 'T12a' || caseId === 'T12b';
const scripted = process.env.STORY_QA_SCRIPTED === 'true';
const compactionBudget = Number(process.env.STORY_QA_COMPACTION_BUDGET || 1536);
const generationBudget = Number(process.env.STORY_QA_GENERATION_BUDGET || 6144);
const wide = process.env.STORY_QA_WIDE_COMPACTION === 'true';
const revisions = {
  A1: '64c6dc52f321e512f109de94907a2fa07d048d28053c2ab1bef29334174bcc3e',
  'B-v2': 'c9ec8ce04cf7223521cb1b3ee93615dff6de349d80f115c44f970c5d222f0f8e',
  'B-v2-r2': '4477f320063b29589ffedcefb44e8382aeeb3ddf064577bfc0e4b2c6bd627f69',
  'B-v2-r3': '0d6983a7012136dcb459ec3686b6b526feb0be40a1040fca83e70dc06106d45f',
};
if (!['T02', 'T06', 'T08', 'T11a', 'T11b', 'T11c', 'T11d', 'T12a', 'T12b'].includes(caseId) || !Object.hasOwn(revisions, arm) || !modelId ||
    process.env.STORY_QA_ISOLATED !== 'true') throw new Error('Run in the isolated Story QA profile.');
if (![1536, 8192].includes(compactionBudget)) throw new Error('Invalid compaction QA budget.');
if (![6144, 16384].includes(generationBudget) || generationBudget === 16384 && (!caseId.startsWith('T11') || !/qwen/iu.test(modelId))) {
  throw new Error('Invalid generation QA budget.');
}
if (wide && !compactionCase) throw new Error('Widened compaction is only for T12.');
if (scripted && (!compactionCase || process.env.HARNESS_MODEL_URL !== 'http://127.0.0.1:1/v1')) throw new Error('Scripted T12 must be offline.');
function safeFailure(error) {
  const rows = [];
  for (let next = error; next && rows.length < 6; next = next.cause ?? next.error) rows.push(next);
  const text = rows.map(item => item.message).filter(Boolean).join(' ');
  if (/summarization truncated at the token cap/u.test(text) || rows.some(item => item.code === 'MAX_TOKENS')) {
    return { code: 'MAX_TOKENS', detail: 'Summarization reached the token cap; no checkpoint committed.' };
  }
  if (/summarization produced no text summary content/u.test(text)) {
    return { code: 'EMPTY_SUMMARY', detail: 'The summarizer returned no visible text.' };
  }
  const nonShrink = text.match(/summary is not smaller than the shadowed content \(\d+ estimated framed tokens >= \d+\)/u)?.[0];
  if (nonShrink) return { code: 'NO_SHRINK', detail: nonShrink };
  const code = rows.map(item => item.code).find(value => typeof value === 'string' && /^[A-Za-z_0-9]{3,64}$/u.test(value));
  const key = process.env.HARNESS_MODEL_KEY;
  const safeText = (key ? text.replaceAll(key, '[redacted]') : text).replace(/Bearer\s+[^\s"']+/gi, 'Bearer [redacted]');
  return { code: code ?? 'unclassified', detail: safeText.slice(0, 300) };
}
const id = 'qa-story-' + randomUUID();
const fixturesPath = '/qa-fixtures/' + (compactionCase ? 't12.json' : 'cases.json');
const fixture = JSON.parse(await readFile(fixturesPath, 'utf8')).cases.find(item => item.id === caseId);
if (!fixture || typeof fixture.prompt !== 'string' || fixture.context !== undefined && typeof fixture.context !== 'string') {
  throw new Error('Missing synthetic fixture.');
}
const background = wide ? await readFile('/qa-fixtures/t12-background.md', 'utf8') : undefined;
const backgroundTail = background?.trimEnd().split(/\r?\n/u).at(-1);
const backgroundSha = background ? createHash('sha256').update(background).digest('hex') : undefined;
if (wide && (Buffer.byteLength(background) < 4500 || backgroundTail.length < 100)) throw new Error('Missing widened fixture evidence.');
const name = arm === 'A1' ? 'story-writing' : 'story-writing-v2';
const skillRoot = '/qa-skills/' + name;
const skillSha = createHash('sha256').update(await readFile(skillRoot + '/SKILL.md')).digest('hex');
if (skillSha !== revisions[arm]) throw new Error('Unexpected skill revision.');
const require = createRequire('/opt/harness/package.json');
const sdk = name => import(pathToFileURL(require.resolve('@deepseek-ai/' + name)));
const models = modelPolicy(JSON.parse(process.env.HARNESS_MODELS)).filter(entry => entry.id === modelId);
if (models.length !== 1 || require('@deepseek-ai/dsh-agent-loop/package.json').version !== '0.2.2-rc.4') {
  throw new Error('Incompatible SDK or model is not in the Gateway catalog.');
}
const { Context } = await sdk('cordis');
const { AgentRegistry } = await sdk('dsh-agent');
const { AgentLoop } = await sdk('dsh-agent-loop');
const { SessionStore } = await sdk('dsh-session');
const { SessionProjectionRegistry } = await sdk('dsh-session-projection');
const { SystemPrompt } = await sdk('dsh-system-prompt');
const { LocalFileSystem } = await sdk('dsh-fs-local');
const { WorkingDirectoryService } = await sdk('dsh-working-directory');
const { NativeToolExecutor } = await sdk('dsh-tool-executor-native');
const { ToolRuntime, defineTool } = await sdk('dsh-tools');
const { LlmRuntime, LlmAdapter, createUserMessage } = await sdk('dsh-llm');
const { SkillRegistry } = await sdk('dsh-skill');
const filesystem = await sdk('dsh-skill-filesystem');
const skillTool = await sdk('dsh-tool-skill');
const pi = await sdk('dsh-llm-pi-ai');

const ctx = new Context(), resources = [], diagnostics = [], compacted = [];
const workspace = '/workspace';
const targetFile = compactionCase ? resolve(workspace, fixture.file) : undefined;
if (targetFile && !['/workspace/ch11.md', '/workspace/chapter.md'].includes(targetFile)) throw new Error('Invalid test file.');
new SystemPrompt(ctx, {});
new SessionStore(ctx);
await ctx.plugin(SessionProjectionRegistry);
await ctx.plugin(AgentRegistry);
new LocalFileSystem(ctx, { cwd: '/workspace', diffBasisMaxBytes: 2 << 20 });
await ctx.plugin(WorkingDirectoryService, { defaultDirectory: '/workspace' });
new ToolRuntime(ctx).setExecutor(new NativeToolExecutor(ctx));
const llm = new LlmRuntime(ctx);
if (!compactionCase) ctx.tools.register(defineTool({
  name: 'read',
  description: 'Read an explicitly requested working reference of the selected skill. Archive originals are not readable in this test.',
  parameters: { file_path: { type: 'string', required: true } },
  output: { schema: { type: 'string' }, render: (_args, value) => [{ type: 'text', text: value }] },
  async execute({ file_path }, { signal }) {
    signal.throwIfAborted();
    const path = resolve(skillRoot, file_path);
    const folder = skillRoot + '/references';
    if (!path.startsWith(folder + sep) || !path.endsWith('.md') || await realpath(path) !== path) throw new Error('qa_reference_not_allowed');
    const bytes = (await stat(path)).size;
    if (bytes > 128 * 1024 || resources.length >= 16) throw new Error('qa_reference_budget');
    const text = await readFile(path, { encoding: 'utf8', signal });
    resources.push({ resource: path.slice(skillRoot.length + 1), bytes: Buffer.byteLength(text) });
    return text;
  },
}));
let engine, compactionFailure;
if (compactionCase) {
  const { TokenMeter } = await sdk('dsh-token-meter');
  const { BasicCompactionEngine } = await sdk('dsh-compaction-basic');
  await ctx.plugin(TokenMeter);
  await ctx.plugin(await sdk('dsh-fs-observation-policy'));
  await ctx.plugin(await sdk('dsh-tool-fs'), { readImage: false, applyPatch: false });
  if (caseId === 'T12b') {
    const ui = dirname(require.resolve('@ai-gateway/harness-ui'));
    const { registerPreciseEditTool } = await import(pathToFileURL(resolve(ui, 'precise-edit-tool.mjs')));
    await registerPreciseEditTool(ctx, { root: workspace, archive: '/story-m1-qa/versions' });
    await writeFile(targetFile, fixture.initial, { flag: 'wx' });
  }
  await symlink(skillRoot + '/references', workspace + '/references', 'dir');
  const deny = { reason: 'qa_tool_not_allowed', info: { code: 'qa_tool_not_allowed' } };
  ctx.tools.guard(exec => {
    if (['skill', 'story_checkpoint'].includes(exec.name)) return;
    const arg = exec.arguments?.file_path;
    if (typeof arg !== 'string' || arg.length > 256) return deny;
    const path = resolve(workspace, arg);
    if (path === targetFile) {
      if (exec.name === 'read') return;
      if (caseId === 'T12a' && exec.name === 'write' && !compacted.length) return;
      if (caseId === 'T12b' && exec.name === 'edit_precise') return;
    }
    if (exec.name === 'read' && (path.startsWith(skillRoot + '/references/') || path.startsWith(workspace + '/references/'))) {
      let actual;
      try { actual = realpathSync(path); } catch { return deny; }
      if (actual.startsWith(skillRoot + '/references/') && actual.endsWith('.md') && resources.length < 16) {
        const file = statSync(actual, { throwIfNoEntry: false });
        if (!file?.isFile() || file.size > 128 * 1024) return deny;
        resources.push({ resource: actual.slice(skillRoot.length + 1), bytes: file.size });
        return;
      }
    }
    return deny;
  });
  if (arm !== 'A1') {
    await mkdir(process.env.DSH_HOME, { recursive: true });
    if (process.env.HARNESS_STORY_M1 === 'admin-v2') {
      const { registerAdminStoryM1 } = await import('/opt/harness/story-m1/profile-admin.mjs');
      await registerAdminStoryM1(ctx);
    } else {
      const { registerIsolatedStoryM1 } = await import('/opt/harness/story-m1/profile.mjs');
      await registerIsolatedStoryM1(ctx);
    }
  }
  engine = new BasicCompactionEngine(ctx, { auto: false, headroomTokens: 8192, maxTokens: compactionBudget });
}
if (scripted) {
  let step = 0;
  const actions = caseId === 'T12a'
    ? [['write', { file_path: 'ch11.md', content: 'Илья прочитал записку Лиды. '.repeat(16) + 'Он сложил записку вдвое.\n' }]]
    : [['read', { file_path: 'chapter.md' }],
       ['edit_precise', { file_path: 'chapter.md', edits: [{ old_text: 'Илья придержал дверь.', new_text: 'Илья придержал дверь локтем.' }] }],
       ['edit_precise', { file_path: 'chapter.md', edits: [{ old_text: 'Лида наконец вынул письмо.', new_text: 'Лида наконец вынула письмо.' }] }]];
  class ScriptedModel extends LlmAdapter {
    async resolveModel(provider, id) { return { provider, id, name: id, context: { contextWindow: 131072 } }; }
    async *stream(options) {
      const action = options.purpose === 'compaction' ? undefined : actions[step++];
      if (action) {
        const [name, fields] = action, id = 'dry-qa-' + step, text = JSON.stringify(fields);
        yield { type: 'block-start', index: 0, blockType: 'tool-call' };
        yield { type: 'tool-call-delta', index: 0, id, name, argumentsDelta: text };
        yield { type: 'block-end', index: 0, block: { type: 'tool-call', id, name, arguments: text } };
        yield { type: 'finish', reason: { kind: 'tool-calls' } };
        return;
      }
      yield { type: 'text-delta', index: 0, text: options.purpose === 'compaction' ? 'Подтверждён первый шаг.' : 'Синтетическое завершение.' };
      yield { type: 'finish', reason: { kind: 'stop' } };
    }
  }
  llm.registerAdapter(['ollama-local'], new ScriptedModel());
} else await ctx.plugin({ inject: ['llm'], apply: scope => pi.apply(scope, pi.Config({ providers: {
  'ollama-local': { api: 'openai-completions', baseURL: process.env.HARNESS_MODEL_URL, apiKeyEnv: 'HARNESS_MODEL_KEY',
    compat: { supportsDeveloperRole: false, maxTokensField: 'max_tokens' },
    headers: { 'X-AI-Harness-Session': id },
    streamIdleTimeoutMs: 240_000, retryPolicy: { mode: 'normal', maxRetries: 0 }, models },
} })) });
await ctx.plugin(AgentLoop, { agents: [] });
await ctx.plugin(SkillRegistry);
await ctx.plugin(filesystem, { includeDefaultRoots: false, customSkillDirs: ['/qa-skills'], watch: false });
await ctx.plugin(skillTool);
if (process.env.STORY_QA_DRY_RUN === 'true') {
  const catalog = await ctx.skills.snapshot({ cwd: '/workspace', signal: AbortSignal.timeout(5000) });
  if (!catalog.complete || catalog.skills.length !== 1 || catalog.skills[0].name !== name) throw new Error('Skill did not load.');
  const loaded = await ctx.skills.get(name, { cwd: '/workspace', signal: AbortSignal.timeout(5000) });
  if (!loaded || !loaded.invocation.userInvocable || loaded.invocation.modelInvocable !== (arm === 'A1')) throw new Error('Wrong skill invocation policy.');
  console.log(JSON.stringify({ caseId, arm, modelId, skillSha, dryRun: true, compactionCase, loadedBytes: Buffer.byteLength(loaded.content) }));
  await ctx.fiber.dispose();
  process.exit(0);
}
const handle = await ctx.agents.create({ sessionId: id, meta: { cwd: '/workspace' },
  agentOptions: { provider: 'ollama-local', model: modelId, maxTokens: generationBudget } });
const agent = handle.agent;
if (engine) agent.ctx.on('agent/pre-step', async ({ turn, signal }, next) => {
  if (compacted.length) return next();
  const surface = agent.session.surface.nodes.map(seq => agent.session.eventAt(seq));
  // Tool-call records are journal-only; only the assistant message and results are on the surface.
  for (const call of agent.session.snapshotEvents().filter(event => event.type === 'tool/call' && event.data.turn === turn &&
      event.data.name === (caseId === 'T12a' ? 'write' : 'edit_precise'))) {
    const events = surface.filter(event => event.data?.turn === turn && event.data?.step === call.data.step);
    const result = events.find(event => event.type === 'tool/result' && event.data.message.toolCallId === call.data.callId);
    if (!result || result.data.message.isError) continue;
    if (caseId === 'T12b') {
      const receipt = JSON.parse(result.data.message.content[0].text);
      if (!receipt.applied || !receipt.verified || receipt.dry_run) continue;
    }
    const first = wide ? surface.find(event => event.type === 'user/message' && event.data.source?.kind === 'story-qa-background')
      : events.find(event => event.type === 'assistant/message');
    if (!first) continue;
    const last = events.findLast(event => event.type === 'tool/result');
    let reduced;
    try { reduced = await engine.compactRegion(first.seq, last.seq, agent, signal); }
    catch (error) { compactionFailure = safeFailure(error); throw error; }
    compacted.push({ removed: reduced.shadowedSeqs.length, afterStep: call.data.step });
    break;
  }
  return next();
});
if (wide) agent.ctx.on('agent/pre-step', async ({ step }, next) => {
  const decision = await next();
  if (step !== 1 || decision.kind !== 'enter') return decision;
  // Keep the current user request outside the replaced range, in both arms.
  return { ...decision, messages: [...decision.messages, createUserMessage({ source: { kind: 'story-qa-background' },
    content: [{ type: 'text', text: background }] })] };
});
const lease = createHarnessLease({ sessionId: id, endpoint: taskEndpoint(process.env.HARNESS_MODEL_URL),
  key: process.env.HARNESS_MODEL_KEY, admissionRetries: 0 });
const handoff = createGPUHandoff();
if (!scripted) await ctx.plugin({ inject: ['llm', 'sessionProjections'], apply: scope =>
  registerCompactionCalls(scope, handoff, sessionId => sessionId === id ? { agent, lease } : undefined) });
ctx.on('llm/stream', (options, next) => {
  const skill = options.messages.find(message => message.source?.kind === 'skill-invocation' && message.source.name === name);
  const text = skill?.content?.find(block => block.type === 'text')?.text ?? '';
  const receipt = text.split('\n').find(line => line.startsWith('{"complete":true,"totalBytes":'));
  const point = options.messages.find(message => message.source?.kind === 'story-volatile-context');
  const contains = value => options.messages.some(message => message.content.some(block => block.type === 'text' && block.text.includes(value)));
  if (diagnostics.length < 30) diagnostics.push({ purpose: options.purpose ?? 'step', skillBytes: Buffer.byteLength(text),
    afterCompaction: compacted.length > 0, checkpointBytes: Buffer.byteLength(point?.content[0].text ?? ''),
    automaticResources: receipt ? JSON.parse(receipt).files.map(file => ({ resource: file.file, bytes: file.bytes })) : [],
    ...(wide && { originalPromptVisible: contains(fixture.prompt), oldTailVisible: contains(backgroundTail) }) });
  return next();
});
try {
  const timer = setTimeout(() => { agent.cancel({ kind: 'user' }); }, (generationBudget === 16384 ? 12 : 6) * 60_000);
  try {
    agent.followup(createUserMessage({ source: { kind: 'user' },
      content: [{ type: 'text', text: '/' + name + ' ' + fixture.prompt + (fixture.context ? '\n\n' + fixture.context : '') }] }));
    await agent.whenIdle();
  } finally { clearTimeout(timer); }
  const events = agent.session.snapshotEvents();
  const ending = events.findLast(event => event.type === 'turn/end')?.data.reason;
  const reason = ending?.kind ?? 'missing';
  const replies = events.filter(event => event.type === 'assistant/message').flatMap(event =>
    event.data.message.content.filter(block => block.type === 'text').map(block => block.text));
  const file = targetFile ? await readFile(targetFile, 'utf8').catch(() => null) : undefined;
  const expectedFile = caseId === 'T12b' ? fixture.initial.replace('Илья придержал дверь.', 'Илья придержал дверь локтем.')
    .replace('Лида наконец вынул письмо.', 'Лида наконец вынула письмо.') : undefined;
  const expectedFileMatched = expectedFile === undefined ? undefined : file === expectedFile;
  const expectedBoundaryMatched = caseId === 'T12a' ? file?.trimEnd().endsWith('Он сложил записку вдвое.') === true : undefined;
  const invocations = events.filter(event => event.type === 'tool/call');
  const toolCalls = invocations.map(event => event.data.name);
  const invokedById = new Map(invocations.map(event => [event.data.callId, event.data.name]));
  const toolFailures = events.filter(event => event.type === 'tool/result' && event.data.message.isError).map(event => {
    const { message, error } = event.data;
    const code = error?.code ?? message.content.find(block => block.type === 'text')?.text.match(/(?:^|Error: )([a-z][a-z_]{2,63})(?:$|[:\s])/u)?.[1];
    return { call: message.toolCallId, tool: invokedById.get(message.toolCallId), code: code ?? 'tool_error' };
  });
  const checkpointLeaked = JSON.stringify(events).includes('"kind":"story-volatile-context"');
  console.log(JSON.stringify({ id, caseId, arm, modelId, skillSha, reason, scripted, generationBudget, replies, diagnostics, resources, compacted, file,
    expectedFileMatched, expectedBoundaryMatched,
    toolCalls, toolFailures, checkpointLeaked, compactionBudget: compactionCase ? compactionBudget : undefined, compactionFailure, backgroundSha,
    turnFailure: reason === 'error' ? safeFailure(ending.error) : undefined }));
  if (reason !== 'completed' || !replies.some(text => text.trim()) || !diagnostics.some(item => item.skillBytes)) process.exitCode = 2;
  if (compactionCase && (!compacted.length || checkpointLeaked ||
      arm !== 'A1' && !diagnostics.some(item => item.afterCompaction && item.purpose === 'step' && item.checkpointBytes > 0))) process.exitCode = 2;
  if (wide && (!diagnostics.some(item => item.purpose === 'compaction' && item.oldTailVisible) ||
      !diagnostics.some(item => item.afterCompaction && item.purpose === 'step' && item.originalPromptVisible && !item.oldTailVisible))) process.exitCode = 2;
  if (expectedFileMatched === false || expectedBoundaryMatched === false) process.exitCode = 2;
} finally {
  try { await lease.release(); } finally { await handle.dispose(); await ctx.fiber.dispose(); }
}
