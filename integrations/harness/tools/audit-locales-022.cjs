const fs = require('node:fs');
const path = require('node:path');

const english = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const root = path.resolve(process.argv[3]);
const nativeRussian = process.argv[4] ? JSON.parse(fs.readFileSync(process.argv[4], 'utf8')) : {};
const translated = {};
for (const name of fs.readdirSync(root).filter(name => /^ru-.*\.json$/.test(name))) {
  for (const [namespace, entries] of Object.entries(JSON.parse(fs.readFileSync(path.join(root, name), 'utf8')))) {
    translated[namespace] ??= {};
    for (const [key, text] of Object.entries(entries)) {
      if (typeof text !== 'string' || Object.hasOwn(translated[namespace], key)) throw new Error(`Invalid translation: ${namespace}.${key}`);
      translated[namespace][key] = text;
    }
  }
}
const missing = [], fallback = [], stale = [], placeholders = [];
const params = text => [...text.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map(match => match[1]).sort().join(',');
for (const [namespace, entries] of Object.entries(english)) {
  for (const [key, value] of Object.entries(entries)) {
    const override = translated[namespace]?.[key];
    const translatedValue = override ?? nativeRussian[namespace]?.[key];
    if (translatedValue === undefined) missing.push(`${namespace}.${key}`);
    else {
      if (override === undefined) fallback.push(`${namespace}.${key}`);
      if (params(value) !== params(translatedValue)) placeholders.push({ key:`${namespace}.${key}`, english:value, actual:translatedValue, native:nativeRussian[namespace]?.[key] });
    }
  }
}
for (const [namespace, entries] of Object.entries(translated)) {
  if (!Object.hasOwn(english, namespace)) continue; // Third-party and gateway namespaces use separate catalogs.
  for (const key of Object.keys(entries)) if (!Object.hasOwn(english[namespace], key)) stale.push(`${namespace}.${key}`);
}
console.log(JSON.stringify({ namespaces:Object.keys(english).length, missing, nativeFallbackCount:fallback.length, stale, placeholders }, null, 2));
if (missing.length || placeholders.length) process.exitCode = 1;
