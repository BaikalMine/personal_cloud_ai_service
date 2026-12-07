import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';

// Port the two removed roots() calls only for the audited production plugin.
const path = '/opt/mnemon-plugins/node_modules/dsh-mnemon/lib/index.js';
const source = await readFile(path, 'utf8');
assert.equal(createHash('sha256').update(source).digest('hex'), 'add0501cd6b9f3c3889abee0fcefac5a1401767d3ef79474f1f7fdf79ef1f678');
assert.equal(JSON.parse(await readFile('/opt/harness/node_modules/@deepseek-ai/dsh/package.json')).version, '0.2.2-rc.4');
let result = source;
for (const [before, after] of [
  ['for (const agent of this.ctx.agents.roots())', 'for (const agent of this.ctx.agents.list().filter(a => a.session.header && a.session.header.origin === void 0))'],
  ['if (!this.ctx.agents.roots().includes(agent)) return;', 'if (!agent.session.header || agent.session.header.origin !== void 0 || this.ctx.agents.get(agent.id) !== agent) return;'],
]) {
  assert.equal(result.split(before).length, 2);
  result = result.replace(before, after);
}
await writeFile(path, result);
