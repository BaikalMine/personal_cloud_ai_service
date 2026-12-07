const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const root = path.resolve(__dirname, '../ui');
const english = JSON.parse(fs.readFileSync(path.resolve(__dirname, '../../../artifacts/harness-english.json'), 'utf8'));
const translated = {};
for (const file of fs.readdirSync(root).filter(name => /^ru-.*\.json$/.test(name))) {
  for (const [ns, entries] of Object.entries(JSON.parse(fs.readFileSync(path.join(root, file), 'utf8')))) {
    translated[ns] ??= {};
    for (const [key, value] of Object.entries(entries)) {
      assert.equal(typeof value, 'string', `${ns}.${key}`);
      assert.ok(!(key in translated[ns]), `Duplicate ${ns}.${key}`);
      assert.ok(key in (english[ns] || {}), `Unknown ${ns}.${key}`);
      const placeholders = text => [...text.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map(match => match[1]).sort();
      assert.deepEqual(placeholders(value), placeholders(english[ns][key]), `Placeholders in ${ns}.${key}`);
      translated[ns][key] = value;
    }
  }
}
const missing = [];
for (const [ns, entries] of Object.entries(english)) {
  for (const key of Object.keys(entries)) if (!(key in (translated[ns] || {}))) missing.push(`${ns}.${key}`);
}
assert.deepEqual(missing, [], 'Missing Russian translations');
console.log(`All ${Object.keys(english).length} namespaces and ${Object.values(english).reduce((count, entries) => count + Object.keys(entries).length, 0)} translations verified`);
