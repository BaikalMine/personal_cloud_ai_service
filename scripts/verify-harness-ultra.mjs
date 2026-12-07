import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { readFile, mkdir, writeFile } from 'node:fs/promises';
import { createHarnessLease, taskEndpoint } from '/opt/harness/node_modules/@ai-gateway/harness-ui/task-lease.mjs';
import { createGPUHandoff } from '/opt/harness/node_modules/@ai-gateway/harness-ui/gpu-handoff.mjs';
import { registerUltraTool } from '/opt/harness/node_modules/@ai-gateway/harness-ui/ultra-tool.mjs';

const sessionId = `ultra-verification-${randomUUID()}`;
const gate = createGPUHandoff();
const lease = createHarnessLease({ sessionId, endpoint: taskEndpoint(process.env.HARNESS_MODEL_URL), key: process.env.HARNESS_MODEL_KEY });
gate.add(lease);
let tool;
await registerUltraTool({ tools: { register: value => { tool = value; } }, systemPrompt: { context: () => {} } }, gate);
assert.equal(tool.name, 'krea_ultra');
const signal = AbortSignal.timeout(1200000);
const exec = { signal, agent: { ctx: {
  workingDirectory: { ensure: async () => '/workspace' },
  fs: { resolve: async value => value, readBytes: async value => new Uint8Array(await readFile(value)) },
} } };
const catalog = await tool.execute({ action: 'catalog' }, exec);
assert(catalog.models.length > 0);
assert.equal(catalog.workflow, 'krea2-pro');
assert((await readFile('/workspace/services/krea-ultra/server.py', 'utf8')).includes('class Service'));
console.log(JSON.stringify({ phase: 'catalog', models: catalog.models.length, loras: catalog.loras.length, source_access: true }));
if (process.env.ULTRA_VERIFY_GENERATE !== 'true') process.exit(0);

const model = JSON.parse(process.env.HARNESS_MODELS).find(x => x.id.includes('27b-q6')).id;
async function modelProbe(label) {
  const done = await gate.model(lease, signal);
  try {
    const response = await fetch(process.env.HARNESS_MODEL_URL.replace(/\/$/, '')+'/chat/completions', {
      method: 'POST', headers: { Authorization: `Bearer ${process.env.HARNESS_MODEL_KEY}`, 'Content-Type': 'application/json', 'X-AI-Harness-Session': sessionId },
      body: JSON.stringify({ model, messages: [{ role: 'user', content: 'Reply with OK only.' }], max_tokens: 8, stream: false }), signal,
    });
    if (!response.ok) throw new Error(`Model probe ${label}: HTTP ${response.status} ${(await response.text()).slice(0, 200)}`);
    const value = await response.json();
    assert(value.choices?.length);
    console.log(JSON.stringify({ phase: label, model_response: true, tokens: value.usage?.completion_tokens }));
  } finally { done(); }
}
const results = [];
try {
  await modelProbe('model_before_image');
  console.log(JSON.stringify({ phase: 'generation_start' }));
  const first = process.env.ULTRA_VERIFY_REUSE_JOB ? {
    ...await tool.execute({action:'status',job_id:process.env.ULTRA_VERIFY_REUSE_JOB},exec),
    files:[{path:`/workspace/generated/krea-ultra/${process.env.ULTRA_VERIFY_REUSE_JOB}/1.png`,description:'Krea2 Ultra verified original'}],
  } : await tool.execute({ action: 'generate', images: [], request: {
    prompt: 'A professional studio product photograph of a green glazed ceramic vase with a single white flower, on a charcoal tabletop. Neutral gray background, soft window light, realistic ceramic texture, clean composition. No text.',
    negative_prompt: 'blurry, distorted geometry, watermark, text', width: 768, height: 1024, seed: 42, upscale: 2,
  } }, exec);
  assert.equal(first.state, 'completed');
  assert(first.files.length);
  const png = await readFile(first.files[0].path);
  assert.equal(png.subarray(0, 8).toString('hex'), '89504e470d0a1a0a');
  results.push({ ...first, width: png.readUInt32BE(16), height: png.readUInt32BE(20) });
  console.log(JSON.stringify({ phase: 'generation_complete', id: first.id, width: results[0].width, height: results[0].height, seconds: first.elapsed_seconds }));
  await modelProbe('model_after_image');
  console.log(JSON.stringify({ phase: 'reference_edit_start' }));
  const second = await tool.execute({ action: 'generate', images: [first.files[0].path], request: {
    mode: 'references', prompt: 'Keep the same ceramic vase, flower, composition, camera angle, table and lighting as the reference. Change only the vase glaze to deep red. A realistic studio product photograph, no text.',
    negative_prompt: 'blurry, distorted geometry, watermark, text', megapixels: 0.5, match_source: true, seed: 43, upscale: 1,
  } }, exec);
  assert.equal(second.state, 'completed');
  const edited = await readFile(second.files[0].path);
  results.push({ ...second, width: edited.readUInt32BE(16), height: edited.readUInt32BE(20) });
  assert(Math.abs(results[1].width/results[1].height-results[0].width/results[0].height)<0.02);
  console.log(JSON.stringify({ phase: 'reference_edit_complete', id: second.id, width: results[1].width, height: results[1].height, seconds: second.elapsed_seconds }));
  await modelProbe('model_after_edit');
} finally {
  await lease.release();
}
await mkdir('/workspace/generated/krea-ultra-verification', { recursive: true });
await writeFile('/workspace/generated/krea-ultra-verification/result.json', JSON.stringify({ ok: true, results }, null, 2));
console.log(JSON.stringify({ phase: 'complete', ok: true, jobs: results.map(x => x.id) }));
