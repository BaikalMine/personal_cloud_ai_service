import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';

const root = '/opt/harness/node_modules/@deepseek-ai/dsh-web-app';
const expected = new Map([
  ['cordis.patch.yml', '3c9f5c1d8a132852703e0304268b7024c3b6980033e82f17d8a1ac7330f119b9'],
  ['presets/standard.patch.yml', '5acb568a8e86041bf1ded8f1eceae5581e2c9f635b383ab714d6e82baa13acda'],
  ['presets/ptc.patch.yml', '81332bd4559cfeafccdbc9d433a31e1638470615e2eabd99198b3ee8b5da68a2'],
  ['presets/cordis.patch.yml', '94c9a55eb4314e8fa11831f821d09310d9971442df0e18dd717fabb4ae5098ac'],
]);
const sha = data => createHash('sha256').update(data).digest('hex');
const config = new Map();
for (const [file, digest] of expected) {
  const text = await readFile(join(root, file), 'utf8');
  assert.equal(sha(text), digest, 'Unreviewed tenant bundle: ' + file);
  config.set(file, text);
}
function replaceOnce(text, rule, next) {
  assert.equal([...text.matchAll(rule)].length, 1, 'Expected one pinned skill declaration');
  return text.replace(rule, next);
}
const host = 'cordis.patch.yml';
config.set(host, replaceOnce(config.get(host),
  /^( +)(name: '@deepseek-ai\/dsh-skill-office')(?=\n)/gmu,
  '$1$2\n$1disabled: true'));
for (const [file, text] of config) {
  if (file === host) continue;
  config.set(file, replaceOnce(text,
    /^( +)customSkillDirs:\n\s+- !!js [^\n]*'@deepseek-ai\/dsh-agent-preset\/package\.json'[^\n]*, 'skills'\)$/gmu,
    '$1customSkillDirs: []'));
}
// Leave native discovery roots intact: the tenant's HOME, DSH_HOME and workspace.
for (const [file, text] of config) await writeFile(join(root, file), text, 'utf8');
