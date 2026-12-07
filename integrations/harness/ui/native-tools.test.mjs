import assert from 'node:assert/strict';
import test from 'node:test';
import { configureLocalNativeTools, inject } from './index.mjs';

test('legacy native presentation applies only to local agents', async () => {
  assert.deepEqual(inject,['tools','systemPrompt','fs','workingDirectory','userQuestions','sessionProjections']);
  const modes=[];
  await configureLocalNativeTools({options:{provider:'ollama-local'},ctx:{tools:{presentAs:mode=>modes.push(mode)}}});
  await configureLocalNativeTools({options:{provider:'other'},ctx:{tools:{presentAs(){throw new Error('foreign agent modified');}}}});
  assert.deepEqual(modes,['native']);
});

test('alpha.3 selects the native registry on the local agent scope', {skip: process.env.HARNESS_ALPHA3_TEST !== '1'}, async () => {
  const { NativeToolRegistry } = await import('@deepseek-ai/dsh-tool-registry-native');
  const roots = [];
  const scopedTools = { setRoot: root => roots.push(root) };
  await configureLocalNativeTools({ model:{current:() => ({ provider:'ollama-local' })}, ctx:{tools:scopedTools} });
  await configureLocalNativeTools({ model:{current:() => ({ provider:'other' })}, options:{provider:'ollama-local'}, ctx:{tools:scopedTools} });
  assert.equal(roots.length,1);
  assert(roots[0] instanceof NativeToolRegistry);
});
