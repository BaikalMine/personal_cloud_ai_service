// Test-only: load staged sources under their real npm identities. No install or writes.
import { registerHooks } from 'node:module';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const harness = new URL('../../', import.meta.url);
const artifacts = new URL('../../artifacts/', harness);
const candidate = new URL('harness-022-rc4-candidate/', artifacts);
const modules = new URL('node_modules/', candidate);
const stage = pathToFileURL(resolve(process.env.HARNESS_BACKEND_STAGE) + '/');
const { files } = JSON.parse(readFileSync(new URL('receipt.json', stage)));
const overlay = new URL('overlay/', stage);
const deployed = new URL('harness-022-rc4-audit/deployed/', artifacts);
registerHooks({
  resolve(specifier, context, next) {
    if (specifier === 'koffi' && process.platform === 'win32' && context.parentURL?.startsWith(modules.href))
      return next(new URL('host-test/node_modules/koffi/index.js', stage).href, context);
    if (specifier.startsWith('/opt/harness/node_modules/'))
      return next(new URL(specifier.slice('/opt/harness/node_modules/'.length), modules).href, context);
    if (['/opt/harness/local-model-fetch.mjs','/opt/harness/large-bash-transport.mjs'].includes(specifier))
      return next(new URL(specifier.split('/').pop(), harness).href, context);
    if (specifier.startsWith('./gateway-') && context.parentURL?.startsWith(modules.href)) {
      const file = new URL(specifier, context.parentURL).href.slice(modules.href.length);
      if (files[file]?.pristine === null) return next(new URL(file, overlay).href, context);
    }
    if ((context.parentURL?.startsWith(harness.href) || context.parentURL?.startsWith(deployed.href))
      && /^(?:@deepseek-ai\/|undici$|yaml$|zod$)/.test(specifier)) {
      return next(specifier, {...context, parentURL:new URL('package.json', candidate).href});
    }
    return next(specifier, context);
  },
  load(url, context, next) {
    // Run the portable path assertions against the deployed plugin, not the newer checkout.
    if (url === new URL('@ai-gateway/harness-ui/ultra-tool.test.mjs', deployed).href)
      return {...next(url, context), source:readFileSync(new URL('ui/ultra-tool.test.mjs', harness))};
    if (url === new URL('@ai-gateway/harness-ui/narration-recovery.mjs', deployed).href)
      return {...next(url, context), source:readFileSync(new URL('@ai-gateway/harness-ui/narration-recovery.mjs', overlay))};
    if (url.startsWith(modules.href)) {
      const file = url.slice(modules.href.length);
      if (files[file]) return {...next(url, context), source:readFileSync(new URL(file, overlay))};
    }
    return next(url, context);
  },
});
