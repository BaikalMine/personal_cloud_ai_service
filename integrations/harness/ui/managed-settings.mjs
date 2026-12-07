import { readFile, writeFile } from 'node:fs/promises';
import { createHash } from 'node:crypto';

const RC5_SETTINGS_SHA256 = '0555eec2df1ca392a1167e637f287ac9963dbd2b0a230089c2a41be079c490e3';
const RC4_SETTINGS_SHA256 = 'ebf76f56c79225a3bf484345305ee042f89ed13edd73cc76f8b16766628a17e6';

export function isManagedSettingsPage(location, origins) {
  return Boolean(location && location.protocol === 'https:' &&
    origins.includes(location.origin) && location.pathname.startsWith('/harness/'));
}

export function parseManagedOrigins(value = '') {
  return value.split(',').filter(Boolean).map(value => {
    const url = new URL(value);
    if (url.protocol !== 'https:' || url.origin !== value || url.username || url.password || url.hostname.includes('*')) {
      throw new Error('Managed Harness settings require an exact HTTPS origin');
    }
    return url.origin;
  });
}

export async function patchManagedSettings(path, value) {
  const origins = parseManagedOrigins(value);
  const source = await readFile(path, 'utf8');
  if ([RC5_SETTINGS_SHA256,RC4_SETTINGS_SHA256].includes(createHash('sha256').update(source).digest('hex'))) {
    console.log('Managed settings: verified native host settings implementation');
    return;
  }
  const original = 'const persistence = ctx.remote.$host.isLoopback ? "host" : "memory";';
  if (source.split(original).length !== 2) throw new Error('Unsupported upstream settings policy; reverify before upgrading');
  const policy = `(${isManagedSettingsPage.toString()})(globalThis.location, ${JSON.stringify(origins)})`;
  await writeFile(path, source.replace(original,
    `const persistence = (ctx.remote.$host.isLoopback || ${policy}) ? "host" : "memory";`));
  console.log(`Managed settings policy: ${origins.length} exact HTTPS origins, Harness mount only`);
}
