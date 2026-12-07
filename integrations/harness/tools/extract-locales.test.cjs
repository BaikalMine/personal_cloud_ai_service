const test = require('node:test');
const assert = require('node:assert/strict');
const { dictionaries } = require('./extract-locales.cjs');

test('resolves static member expressions in dictionaries without executing source', () => {
  const source = `const tokens = {en:{goal:'goal', plan:'plan'}};
    const en = { first:tokens.en.goal, second:tokens['en']['plan'], joined:['one','two'].join(' ') };
    ctx.locale.register('command', {en});`;
  assert.deepEqual(dictionaries(source), { command:{ first:'goal', second:'plan', joined:'one two' } });
});

test('unknown or executable values fail closed', () => {
  assert.throws(() => dictionaries(`const en = { bad:process.exit() }; ctx.locale.register('test',{en});`), /Unsupported locale expression/);
  assert.throws(() => dictionaries(`const en = { bad:unknown.value }; ctx.locale.register('test',{en});`), /Unsupported locale expression/);
});
