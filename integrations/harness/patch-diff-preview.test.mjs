import assert from 'node:assert/strict';
import test from 'node:test';
import { patchDiffPreview } from './patch-diff-preview.mjs';

const oldRenderer = `return diffBody !== null ? jsx(DiffBlock, {
                    ...diffBody.card,
					labels: diffLabels,
					maxLines: 9,
                    className: diffBody
                }) : null;`;

test('expands ordinary diffs while keeping a bounded large-diff preview', () => {
  const patched = patchDiffPreview(oldRenderer);
  assert.match(patched, /maxLines: 300/);
  assert.equal(patchDiffPreview(patched), patched);
});

test('rejects unexpected renderer versions rather than patching the wrong code', () => {
  assert.throws(() => patchDiffPreview(oldRenderer.replace('maxLines: 9', 'maxLines: 8')));
  assert.throws(() => patchDiffPreview(oldRenderer + oldRenderer));
});
