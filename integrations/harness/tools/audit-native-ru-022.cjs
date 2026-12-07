const fs = require('node:fs');
const path = require('node:path');
const native = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const ui = path.resolve(process.argv[3]);
const retained = name => name.startsWith('gateway') || ['mnemon', 'dsh-context', 'skills-manager'].includes(name);
const namespaces = {};
for (const name of fs.readdirSync(ui).filter(name => /^ru-.*\.json$/.test(name))) {
  const file = JSON.parse(fs.readFileSync(path.join(ui, name), 'utf8'));
  for (const [namespace, entries] of Object.entries(file)) {
    const result = namespaces[namespace] ??= { retained:retained(namespace), keys:0, changed:0, missing:[] };
    for (const [key, value] of Object.entries(entries)) {
      result.keys++;
      if (native[namespace]?.[key] === undefined) result.missing.push(key);
      else if (native[namespace][key] !== value) result.changed++;
    }
  }
}
const skipped = Object.entries(namespaces).filter(([, value]) => !value.retained);
const summary = {
  retainedNamespaces:Object.keys(namespaces).length - skipped.length,
  skippedNamespaces:skipped.length,
  skippedKeys:skipped.reduce((sum, [, value]) => sum + value.keys, 0),
  changedFromNative:skipped.reduce((sum, [, value]) => sum + value.changed, 0),
  absentFromNative:skipped.reduce((sum, [, value]) => sum + value.missing.length, 0),
  namespaces:Object.fromEntries(skipped.filter(([, value]) => value.changed || value.missing.length)),
};
console.log(JSON.stringify(summary, null, 2));
