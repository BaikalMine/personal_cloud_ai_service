import { createHash } from 'node:crypto';
import { Script } from 'node:vm';
import { transformAlpha3Client } from './patch-ui-rc4.mjs';
import { createWordDiff } from './word-diff.mjs';

export const alpha3Inputs = Object.freeze({
  chat: '887a5f8a6d374f4b1172ec9f3c2cc998da23085037929c9c007f07bee84ffbc4',
  conversation: 'e2afe14056ca59dd68c9fe659f149de194f23f5aaa518bd0327b83d5f85585af',
  attachment: '862b7a263156a24c78d7ccf8b276b7217328871aca9b5a913d8dc03a4a3f0b9c',
  tool: '6e62272c2c056facd39c7865ef1e963a7103e0692c55267beb78071163f5e01e',
  goal: '5d9e56eaa1195e265188a11e3a7b48b0c92fe57444cba3fba088f8f94ae98c52',
  deliverables: '46de4cff06c62d90b97b765173f77b8f5b2dc6959dc9beaa13a18529cbd5889c',
  'sidebar-files': 'fc6f2603dc69189f7614e9254c4f94cfba29a45db314e30b7b1eb890c869031f',
  workspace: 'c5184d5269e85aaef6b03a845555094ba22f28e19c95b2ba1f694fdd687d089b',
  'settings-account': 'b273bb6f457c7d4fb2abacc6fe73dccf8289cfbd47899f003dc701795314a31e',
  primitives: 'cda2b04c1774f39eb44280aef775a0ca071429d80a08c6b9311b6344a84cbb9b',
});

function patchPrimitives(input) {
  const engine = 'var Diff=class{diff(oldStr,newStr,options={})';
  const api = 'diffWithOptionsObj(oldTokens,newTokens,options,callback){';
  if (input.split(engine).length !== 2 || input.split(api).length !== 2 ||
      input.indexOf(api) < input.indexOf(engine)) throw new Error('Unsupported alpha3 native diff engine');
  let source = input;
  const edit = (from, to, count = 1) => {
    if (source.split(from).length !== count + 1) throw new Error('Unexpected alpha3 diff anchor: ' + from);
    source = source.replaceAll(from, () => to);
  };
  // Alpha3 serves the diff renderer and its jsdiff dependency in the primitives client.
  const component = 'function DiffBlock({diffs,labels,maxLines=16,className}){';
  edit(component, 'const gatewayNativeWordDiff=(' + createWordDiff.toString() + ')(Diff);' + component);
  edit('const rows=(0,react.useMemo)(()=>buildRows(diffs),[diffs]);',
    'const rows=(0,react.useMemo)(()=>gatewayNativeWordDiff.annotate(buildRows(diffs)),[diffs]);');
  const row = 'className:clsx(DiffBlock_module_css_default.line,ROW_CLASS[row.kind]),';
  edit(row + 'children:row.text', row + 'style:gatewayNativeWordDiff.rowStyle(row),children:gatewayNativeWordDiff.render(row,react_jsx_runtime.jsx)', 2);
  edit('exports.DiffBlock=DiffBlock;', 'exports.DiffBlock=DiffBlock;exports.gatewayWordDiff=gatewayNativeWordDiff;');
  return source;
}

export function patchAlpha3Client(name, input) {
  if (!Object.hasOwn(alpha3Inputs, name) || createHash('sha256').update(input).digest('hex') !== alpha3Inputs[name]) {
    throw new Error('Unexpected pristine alpha3 bundle: ' + name);
  }
  const output = name === 'primitives' ? patchPrimitives(input) : transformAlpha3Client(name, input);
  new Script(output, { filename: name });
  return output;
}
