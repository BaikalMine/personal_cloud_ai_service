import { readFile } from 'node:fs/promises';
import { test } from 'node:test';
import assert from 'node:assert/strict';

const source = await readFile(new URL('./web/gateway_krea_pro_guard.js', import.meta.url), 'utf8');
let extension;
const toasts = [];
const app = { registerExtension(value) { extension = value; }, extensionManager: { toast: { add(value) { toasts.push(value); } } } };
const load = new Function('app', source.replace(/^import .*;\r?\n/, '').replaceAll('export function ', 'function ') + '\nreturn { conditioningError, protectEncoderSelection };');
const { conditioningError, protectEncoderSelection } = load(app);
const graph = (inputs = { inputcount: 3 }) => ({
  '3541': { class_type: 'LCAnySwitch', inputs },
  '3491': { class_type: 'LCPipeEdit', inputs: { positive: ['3541', 0] } },
});

test('the observed all-disabled graph is rejected before submission', () => {
  assert.match(conditioningError(graph()), /Base Prompt Encode/);
});
for (const [name, id] of [['text', '3537'], ['references', '3538'], ['identity', '3539']]) {
  test(`${name} conditioning is accepted`, () => {
    assert.equal(conditioningError(graph({ inputcount: 3, any_03: [id, 0] })), null);
  });
}
test('wildcard CLIP/MODEL bypass is rejected', () => {
  for (const slot of [1, 2]) assert.match(conditioningError(graph({ inputcount: 3, any_01: ['3492', slot] })), /обход энкодера/);
});
test('unrelated and absent graphs are untouched', () => {
  assert.equal(conditioningError(null), null);
  assert.equal(conditioningError({ '3541': graph()['3541'] }), null);
  assert.equal(conditioningError({ ...graph(), '3491': { class_type: 'Unrelated' } }), null);
});
test('all shipped V29 mode graphs retain a conditioning input', async () => {
  const { readdir } = await import('node:fs/promises');
  const root = new URL('../../../internal/gateway/krea_pro_graphs/', import.meta.url);
  let checked = 0;
  for (const file of await readdir(root)) {
    if (!file.endsWith('.json')) continue;
    const value = JSON.parse(await readFile(new URL(file, root), 'utf8'));
    if (value?.['3541']?.class_type !== 'LCAnySwitch') continue;
    assert.equal(conditioningError(value), null, file);
    checked++;
  }
  assert.equal(checked, 17);
});
test('protection only modifies the matching selector restriction, not toggles or modes', () => {
  const nodes = new Map([[3540, { type: 'LC Bypasser', properties: { toggleRestriction: 'max one' }, widgets_values: [false, false] }], [3541, { type: 'LCAnySwitch' }], [3537, { type: 'LCPromptToConditioning', mode: 4 }], [3538, { type: 'Krea2EncodeRebalance', mode: 4 }]]);
  protectEncoderSelection({ getNodeById: id => nodes.get(id) });
  assert.equal(nodes.get(3540).properties.toggleRestriction, 'always one');
  assert.deepEqual(nodes.get(3540).widgets_values, [false, false]);
  assert.equal(nodes.get(3537).mode, 4);
  nodes.get(3538).type = 'Unrelated';
  nodes.get(3540).properties.toggleRestriction = 'max one';
  protectEncoderSelection({ getNodeById: id => nodes.get(id) });
  assert.equal(nodes.get(3540).properties.toggleRestriction, 'max one');
});
test('frontend wrapper preserves receiver/arguments/result and blocks invalid output', async () => {
  const receiver = {};
  let current = graph({ inputcount: 3, any_03: ['3537', 0] });
  let calls = 0;
  app.graphToPrompt = async function (arg) { assert.equal(this, receiver); assert.equal(arg, 'probe'); calls++; return { output: current }; };
  extension.setup();
  assert.equal((await app.graphToPrompt.call(receiver, 'probe')).output, current);
  current = graph();
  await assert.rejects(app.graphToPrompt.call(receiver, 'probe'), /выключены все энкодеры/);
  assert.equal(calls, 2);
  assert.equal(toasts.at(-1).severity, 'error');
});
