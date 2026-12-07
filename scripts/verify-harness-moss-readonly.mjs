import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { Context } from '/opt/harness/node_modules/@deepseek-ai/cordis/lib/index.js';
import { ToolRuntime } from '/opt/harness/node_modules/@deepseek-ai/dsh-tools/lib/index.js';
import { SystemPrompt } from '/opt/harness/node_modules/@deepseek-ai/dsh-system-prompt/lib/index.js';
import { SessionStore } from '/opt/harness/node_modules/@deepseek-ai/dsh-session/lib/index.js';
import { SessionProjectionRegistry } from '/opt/harness/node_modules/@deepseek-ai/dsh-session-projection/lib/index.js';
import { LocalFileSystem } from '/opt/harness/node_modules/@deepseek-ai/dsh-fs-local/lib/index.js';
import { WorkingDirectoryService } from '/opt/harness/node_modules/@deepseek-ai/dsh-working-directory/lib/index.js';
import { UserQuestionService } from '/opt/harness/node_modules/@deepseek-ai/dsh-user-questions/lib/index.js';
import { apply, inject } from '/opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs';

const ctx = new Context();
new SystemPrompt(ctx, {});
const sessions = new SessionStore(ctx);
new SessionProjectionRegistry(ctx);
new LocalFileSystem(ctx, { cwd: '/tmp', diffBasisMaxBytes: 10 << 20 });
new WorkingDirectoryService(ctx, { defaultDirectory: '/tmp' });
new UserQuestionService(ctx);
ctx.on('user-questions/request', () => { throw new Error('Read-only preparation must not ask for a generation model'); });
const runtime = new ToolRuntime(ctx, { mode: 'native' });
const session = sessions.create('moss-readonly-' + randomUUID(), { meta: { cwd: '/tmp' } });
const agent = { ctx: new Context(), session };
let call = 0;
async function tool(args, name = 'moss_image') {
  assert(!['generate', 'cancel', 'select_model', 'retrieve'].includes(args.action));
  const result = await runtime.execute({ name, callId: 'moss-readonly-' + ++call, arguments: args, agent, signal: AbortSignal.timeout(90000) });
  assert.equal(result.isError, false, JSON.stringify(result));
  return JSON.parse(result.content[0].text);
}
try {
  await ctx.plugin({ inject, apply });
  const started = performance.now();
  const prepared = await tool({ action: 'prepare', guide_profile: 'photographic', request: { megapixels: 1, aspect_ratio: '3:4' } });
  assert.equal(prepared.state, 'prepared');
  assert.equal(prepared.gpu_acquired, false);
  assert.equal(prepared.catalog.workflow, 'moss-image');
  assert(prepared.catalog.models.length > 0);
  assert.equal(prepared.prompt_guide.source, 'promptassistant.EnhancementInstruction');
  assert.equal(prepared.prompt_guide.cfg, 3);
  assert.match(prepared.prompt_guide.instruction, /MOSS/);
  assert.equal(prepared.workflow.defaults.steps, 30);
  assert.equal(prepared.workflow.defaults.seedvr2, false);
  const request = { model: prepared.catalog.models[0].name,
    prompt: 'A blue ceramic teapot on a wooden table, natural window light, detailed ceramic glaze, no people, no text.',
    negative_prompt: 'watermark, blurry', seed: 424242, megapixels: 1, aspect_ratio: '3:4' };
  const base = await tool({ action: 'plan', request });
  assert.equal(base.executor_validated, true);
  assert.equal(base.workflow, 'moss-image');
  assert.equal(base.steps, 30); assert.equal(base.cfg, 3); assert.equal(base.negative_prompt_supported, true);
  assert.equal(base.seedvr2, false);
  const maximum = await tool({ action: 'plan', request: { ...request, megapixels: 4, aspect_ratio: '16:9' } });
  assert.equal(maximum.executor_validated, true);
  assert(maximum.base.width * maximum.base.height <= 4 * 1024 * 1024);
  let upscale;
  if (prepared.catalog.seedvr2_available) {
    upscale = await tool({ action: 'plan', request: { ...request, seedvr2: true, upscale_resolution: 1536 } });
    assert.equal(upscale.executor_validated, true); assert.equal(upscale.seedvr2, true);
  }
  const loras = await tool({ action: 'loras' });
  assert(loras.items.every(item => item.compatibility === 'verified_moss' && !item.excluded));
  const krea = await tool({ action: 'catalog' }, 'krea_ultra');
  assert(krea.models.length > 0);
  console.log(JSON.stringify({ ok: true, tool: 'moss_image', models: prepared.catalog.models.length,
    default_steps: base.steps, default_cfg: base.cfg, negative_prompt: base.negative_prompt_supported,
    native_canvas: base.base, maximum_canvas: maximum.base, seedvr2_validated: !!upscale,
    compatible_loras: loras.total, krea_catalog_available: true, shared_guide_revision: prepared.prompt_guide.revision,
    gpu_jobs_submitted: 0, elapsed_seconds: (performance.now() - started) / 1000 }));
} finally { await ctx.fiber.dispose(); }
