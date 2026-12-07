import { createHash } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { patchAgentLoop } from './patch-agent-loop.mjs';

// Invoked only during a disposable image build, never against a mounted profile.
const require = createRequire('/opt/harness/package.json');
const loop = require.resolve('@deepseek-ai/dsh-agent-loop');
const ui = require.resolve('@ai-gateway/harness-ui');
const digest = source => createHash('sha256').update(source).digest('hex');
const originalUI = await readFile(ui, 'utf8');
const injector = 'export async function apply(ctx) {';
if (require('@deepseek-ai/dsh-agent-loop/package.json').version !== '0.2.2-rc.4' ||
    digest(originalUI) !== 'a07dcdf56c680e6396fbac9e1280a0764eb88e3cda4df66b835c1333b361fad6' ||
    originalUI.split(injector).length !== 2 || !originalUI.includes('registerChatMemoryTools')) {
  throw new Error('Unsupported rc.4 chat_memory image for Story M1');
}
const originalLoop = await readFile(loop, 'utf8');
const nextLoop = patchAgentLoop(originalLoop);
const nextUI = originalUI.replace(injector, `${injector}
  if (process.env.HARNESS_STORY_M1 === 'isolated-v2') {
    const { registerIsolatedStoryM1 } = await import('/opt/harness/story-m1/profile.mjs');
    await registerIsolatedStoryM1(ctx);
  }`);
await writeFile(loop, nextLoop);
await writeFile(ui, nextUI);
await writeFile(join('/opt/harness/story-m1', 'receipt.json'), JSON.stringify({
  version: '0.2.2-rc.4', loop: { from: digest(originalLoop), to: digest(nextLoop) },
  chatMemory: { from: digest(originalUI), to: digest(nextUI) },
}, null, 2) + '\n', { flag: 'wx' });
