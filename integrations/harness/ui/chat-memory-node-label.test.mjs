import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import vm from 'node:vm';

const source = await readFile(new URL('./chat-memory-client.js', import.meta.url), 'utf8');
const label = vm.runInNewContext(source + '\n;memoryNodeLabel');

test('graph labels show arrows without changing the fact text', () => {
  const original = String.raw`A $\rightarrow$ B; B $\Leftarrow$ C.`;
  assert.equal(label(original), 'A \u2192 B; B \u21d0 C.');
  assert.match(original, /\\rightarrow/);
  assert.equal(label(String.raw` X  $ \to $   Y `), 'X \u2192 Y');
});

test('graph labels preserve unknown formulas, code, escaped dollars and clipped previews', () => {
  const values = [
    String.raw`$\frac{1}{2}$`,
    '`$\\rightarrow$`',
    '```tex\n$\\rightarrow$\n```',
    String.raw`\$\rightarrow$`,
    String.raw`$$\rightarrow$$`,
    String.raw`Value $20; unfinished $\rightarrow`,
  ];
  for (const value of values) assert.equal(label(value), value.replace(/\s+/g,' ').trim());
});
