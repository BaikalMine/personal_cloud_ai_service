const fs = require('node:fs');
const { parseExpressionAt } = require('acorn');
const source = fs.readFileSync(process.argv[2], 'utf8');
const anchor = 'h={"tab.context":';
const start = source.indexOf(anchor);
if (start < 0 || source.indexOf(anchor, start + 1) !== -1) throw new Error('Unsupported dsh-context dictionary');
const object = parseExpressionAt(source, start + 2, { ecmaVersion: 'latest' });
if (object.type !== 'ObjectExpression') throw new Error('Invalid dsh-context dictionary');
const dictionary = {};
for (const item of object.properties) {
  if (item.type !== 'Property' || item.computed) throw new Error('Unsupported locale property');
  const key = item.key.name ?? item.key.value;
  const value = item.value.type === 'Literal' ? item.value.value :
    item.value.type === 'TemplateLiteral' && item.value.expressions.length === 0 ? item.value.quasis[0].value.cooked : undefined;
  if (typeof key !== 'string' || typeof value !== 'string' || key in dictionary) throw new Error(`Unsupported locale entry ${key}`);
  dictionary[key] = value;
}
fs.writeFileSync(process.argv[3], JSON.stringify({ 'dsh-context': dictionary }, null, 2) + '\n');
console.log(`Extracted ${Object.keys(dictionary).length} dsh-context strings.`);
