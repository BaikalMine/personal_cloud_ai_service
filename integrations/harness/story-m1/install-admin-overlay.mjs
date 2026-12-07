import { createHash } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { patchAgentLoop } from './patch-agent-loop.mjs';

const require = createRequire('/opt/harness/package.json');
const loop = require.resolve('@deepseek-ai/dsh-agent-loop');
const ui = require.resolve('@ai-gateway/harness-ui');
const sha = text => createHash('sha256').update(text).digest('hex');
const originalUI = await readFile(ui, 'utf8');
const anchor = 'export async function apply(ctx) {';
if (require('@deepseek-ai/dsh-agent-loop/package.json').version !== '0.2.2-rc.4' ||
    sha(originalUI) !== 'a07dcdf56c680e6396fbac9e1280a0764eb88e3cda4df66b835c1333b361fad6' ||
    originalUI.split(anchor).length !== 2 || !originalUI.includes('registerChatMemoryTools')) {
  throw new Error('Unsupported admin rc.4 source');
}
const originalLoop = await readFile(loop, 'utf8');
const nextLoop = patchAgentLoop(originalLoop);
const nextUI = originalUI.replace(anchor, `${anchor}
  if (process.env.HARNESS_STORY_M1 === 'admin-v2') {
    const { registerAdminStoryM1 } = await import('/opt/harness/story-m1/profile-admin.mjs');
    await registerAdminStoryM1(ctx);
  } else if (process.env.HARNESS_STORY_M1 === 'isolated-v2') {
    const { registerIsolatedStoryM1 } = await import('/opt/harness/story-m1/profile.mjs');
    await registerIsolatedStoryM1(ctx);
  }`);
await writeFile(loop, nextLoop);
await writeFile(ui, nextUI);
await writeFile('/opt/harness/story-m1/admin-receipt.json', JSON.stringify({ sdk: '0.2.2-rc.4',
  loop: { from: sha(originalLoop), to: sha(nextLoop) }, chatMemory: { from: sha(originalUI), to: sha(nextUI) },
  defaultEnabled: false, schemaMigration: false }, null, 2) + '\n', { flag: 'wx' });
