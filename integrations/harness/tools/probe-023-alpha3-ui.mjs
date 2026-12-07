import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { probeRc4ClientAnchors, rc4Inputs } from '../ui/patch-ui-rc4.mjs';

const root = '/opt/harness/node_modules';
const pkg = name => join(root, '@deepseek-ai', name);
const target = JSON.parse(readFileSync(join(pkg('dsh'), 'package.json')));
assert.equal(target.version, '0.2.3-alpha.3');
const results = [];
for (const part of Object.keys(rc4Inputs)) {
  try {
    let path;
    if (part === 'web') {
      const assets = join(pkg('dsh-web-frontend'), 'dist', 'assets');
      const entries = readdirSync(assets).filter(name => /^index-.+\.js$/.test(name));
      assert.equal(entries.length, 1, 'Expected one native web entry');
      path = join(assets, entries[0]);
    } else {
      path = join(pkg('dsh-client-ui-' + part), 'lib', 'client.js');
    }
    probeRc4ClientAnchors(part, readFileSync(path, 'utf8'));
    results.push({ part, status: 'anchors-present-unverified' });
  } catch (error) {
    results.push({
      part, status: error.code === 'ENOENT' ? 'missing-upstream-input' : 'requires-port',
      diagnostic: (error.message ?? '').split('\n')[0].slice(0, 100),
    });
  }
}
const report = { target: target.version, state: 'audit-only-not-deployable', results };
console.log(JSON.stringify(report, null, 2));
if (results.some(row => row.status !== 'anchors-present-unverified')) process.exitCode = 2;
