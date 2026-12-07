import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { Context } from '/opt/harness/node_modules/@deepseek-ai/cordis/lib/index.js';
import { ToolRuntime } from '/opt/harness/node_modules/@deepseek-ai/dsh-tools/lib/index.js';
import { SystemPrompt } from '/opt/harness/node_modules/@deepseek-ai/dsh-system-prompt/lib/index.js';
import { SessionStore } from '/opt/harness/node_modules/@deepseek-ai/dsh-session/lib/index.js';
import { SessionProjectionRegistry } from '/opt/harness/node_modules/@deepseek-ai/dsh-session-projection/lib/index.js';
import { LocalFileSystem } from '/opt/harness/node_modules/@deepseek-ai/dsh-fs-local/lib/index.js';
import { WorkingDirectoryService } from '/opt/harness/node_modules/@deepseek-ai/dsh-working-directory/lib/index.js';
import { apply, inject } from '/opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs';

const ctx = new Context();
new SystemPrompt(ctx, {});
const sessions = new SessionStore(ctx);
new SessionProjectionRegistry(ctx);
new LocalFileSystem(ctx, { cwd: '/workspace', diffBasisMaxBytes: 10 << 20 });
new WorkingDirectoryService(ctx, { defaultDirectory: '/workspace' });
const runtime = new ToolRuntime(ctx, { mode: 'native' });
const agent = { ctx: new Context(), session: sessions.create('ultra-dispatch-verification-'+randomUUID(), { meta: { cwd: '/workspace' } }) };
const signal = AbortSignal.timeout(10*60*1000);
let call = 0;
const results = [];
try {
  await ctx.plugin({ apply, inject });
  async function dispatch(args) {
    const result = await runtime.execute({ agent, name: 'krea_ultra', callId: `ultra-verify-${++call}`, arguments: args, signal });
    assert.equal(result.isError, false, JSON.stringify(result));
    return JSON.parse(result.content[0].text);
  }
  const catalog = await dispatch({ action: 'catalog' });
  assert(catalog.models.length);
  assert(!Object.hasOwn(catalog, 'options'));
  console.log(JSON.stringify({phase:'catalog',dispatcher_ok:true,models:catalog.models.length}));
  if (process.env.ULTRA_VERIFY_GENERATE !== 'true') process.exitCode=0;
  else {
    for (const mode of ['text','references']) {
      console.log(JSON.stringify({phase:'starting',mode}));
      const result = await dispatch({ action:'generate', images: mode==='text' ? [] : [results[0].path], request:{
        prompt: mode==='text' ? 'A professional product photograph of a blue ceramic cup on a neutral gray tabletop, soft studio lighting, realistic texture, no text.' : 'A product photograph of the ceramic cup in the reference image, on the same gray tabletop with soft studio lighting, realistic texture, no text.',
        negative_prompt:'blurry, watermark, text',mode,width:512,height:512,seed:mode==='text'?123:124,upscale:1,
      } });
      assert.equal(result.state,'completed');
      const file=result.files[0], png=await readFile(file.path);
      assert.equal(png.subarray(0,8).toString('hex'),'89504e470d0a1a0a');
      assert.equal(png.readUInt32BE(16),512);
      assert.equal(png.readUInt32BE(20),512);
      const history=await dispatch({action:'history',job_id:result.id});
      assert.equal(history.state,'completed');
      assert.equal(history.parameters.width,512);
      assert.equal(history.outputs[0].width,512);
      if(mode==='references')assert.equal(history.inputs.length,1);
      const list=await dispatch({action:'history',q:result.id});
      assert.equal(list.items.length,1);
      results.push({id:result.id,mode,path:file.path,seconds:result.elapsed_seconds,width:512,height:512});
      console.log(JSON.stringify({phase:'completed',...results.at(-1)}));
    }
    await writeFile('/workspace/generated/krea-ultra-dispatch-verification.json',JSON.stringify({ok:true,results},null,2));
  }
} finally { await ctx.fiber.dispose(); await agent.ctx.fiber.dispose(); }
