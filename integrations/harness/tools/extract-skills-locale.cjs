const fs = require('node:fs');
const { parseExpressionAt } = require('acorn');
const source = fs.readFileSync(process.argv[2], 'utf8');
function read(node) {
  if (node.type === 'Literal') return node.value;
  if (node.type === 'TemplateLiteral' && node.expressions.length === 0) return node.quasis[0].value.cooked;
  if (node.type === 'ObjectExpression') {
    const result = {};
    for (const item of node.properties) {
      if (item.type !== 'Property' || item.computed) throw new Error('Unsupported locale property');
      const key = item.key.name ?? item.key.value;
      if (typeof key !== 'string' || key in result) throw new Error(`Invalid locale key ${key}`);
      result[key] = read(item.value);
    }
    return result;
  }
  throw new Error(`Unsupported locale node ${node.type}`);
}
const dictionary = {};
for (const name of ['Ha', 'mo', 'Rr', 'Lr', 'Tr']) {
  const anchor = `${name}={zh:`;
  const start = source.indexOf(anchor);
  if (start < 0 || source.indexOf(anchor, start + 1) !== -1) throw new Error(`Unsupported ${name} locale block`);
  const expression = parseExpressionAt(source, start + name.length + 1, { ecmaVersion: 'latest' });
  const object = read(expression.type === 'SequenceExpression' ? expression.expressions[0] : expression);
  if (!object.en || typeof object.en !== 'object') throw new Error(`Missing ${name} English locale`);
  Object.assign(dictionary, object.en);
}
fs.writeFileSync(process.argv[3], JSON.stringify({ 'skills-manager': dictionary }, null, 2) + '\n');
console.log(`Extracted ${Object.keys(dictionary).length} skills-manager strings.`);
