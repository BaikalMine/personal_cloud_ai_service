import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { dirname, resolve } from 'node:path';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const modules = '/opt/harness/node_modules';
for (const [script, ...args] of [
  ['ui/patch-ui-022.mjs', 'files', modules],
  ['ui/patch-ui-022.mjs', 'chat', modules],
  ['ui/patch-ui-022.mjs', 'ultra', modules],
  ['ui/patch-ui-022.mjs', 'return-menu', modules],
  ['ui/patch-upload-ui.mjs', modules],
  ['patch-enter-behavior.mjs'],
  ['ui/patch-message-queue.mjs'],
  ['tools/patch-mobile-tabs.mjs', `${modules}/@deepseek-ai/dsh-client-ui-conversation/lib/client.js`],
  ['patch-diff-preview.mjs', `${modules}/@deepseek-ai/dsh-client-ui-tool/lib/client.js`],
  ['tools/patch-document-wrap.mjs', `${modules}/@deepseek-ai/dsh-client-ui-deliverables/lib/client.js`],
  ['ui/patch-word-diff.mjs', modules],
  ['tools/rehash-frontend-assets.mjs', `${modules}/@deepseek-ai/dsh-web-frontend/dist`],
  ['ui/reconcile-ui-022.mjs', `${modules}/@ai-gateway/harness-ui`, modules],
  ['tools/merge-native-ru-022.cjs', modules, `${modules}/@ai-gateway/harness-ui`],
]) {
  const result = spawnSync(process.execPath, [resolve(root, script), ...args], { stdio: 'inherit' });
  if (result.status !== 0) throw new Error(`Harness UI patch failed: ${script}`);
  console.log(`Applied ${script}`);
}
