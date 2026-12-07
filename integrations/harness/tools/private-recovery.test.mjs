import test from 'node:test';
import assert from 'node:assert/strict';
import { zstdCompressSync } from 'node:zlib';
import { decodeSessionLog } from './private-session-codec.mjs';
import { literalReplace } from './replay-private-document.mjs';

test('all concatenated compressed frames are recovered', () => {
  const a = zstdCompressSync(Buffer.from('first synthetic record\n')), b = zstdCompressSync(Buffer.from('second synthetic record\n'));
  assert.equal(decodeSessionLog(Buffer.concat([a, b]), true).toString(), 'first synthetic record\nsecond synthetic record\n');
  assert.throws(() => decodeSessionLog(Buffer.concat([a, b.subarray(0, -2)]), true));
});
test('exact replay rejects missing and ambiguous anchors', () => {
  assert.equal(literalReplace('before\nkeep\nafter', 'keep', 'restored'), 'before\nrestored\nafter');
  assert.throws(() => literalReplace('unchanged', 'missing', 'new'), /basis_missing/);
  assert.throws(() => literalReplace('same same', 'same', 'new'), /basis_ambiguous/);
});
