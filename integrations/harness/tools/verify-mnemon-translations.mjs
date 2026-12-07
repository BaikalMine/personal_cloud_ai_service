import { readFile, readdir } from 'node:fs/promises';
import { execFileSync } from 'node:child_process';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = dirname(dirname(fileURLToPath(import.meta.url)));
const source = process.argv[2];
if (!source) throw new Error('Supply the installed dsh-mnemon client.js path');
const reference = JSON.parse(execFileSync(process.execPath, [join(root, 'tools/extract-mnemon-reference.mjs'), source], { encoding:'utf8', maxBuffer:8 * 1024 * 1024 })).mnemon;
const translated = {};
for (const file of (await readdir(join(root, 'ui'))).filter(name => /^ru-mnemon(?:-[a-z]+)?\.json$/.test(name)).sort()) {
  const dictionary = JSON.parse(await readFile(join(root, 'ui', file), 'utf8')).mnemon;
  for (const [key, value] of Object.entries(dictionary)) {
    if (key in translated || typeof value !== 'string' || !(key in reference)) throw new Error(`Invalid translation: ${key}`);
    const tokens = text => [...new Set(text.match(/\{[a-zA-Z_][a-zA-Z0-9_]*\}/g) || [])].sort().join(',');
    if (tokens(value) !== tokens(reference[key])) throw new Error(`Placeholder mismatch: ${key}`);
    translated[key] = value;
  }
}
const missing = Object.keys(reference).filter(key => !(key in translated));
if (missing.length) throw new Error(`Untranslated Mnemon keys (${missing.length}): ${missing.join(', ')}`);
for (const [key, required] of Object.entries({
  'overview.deleteWarning':['все','без возможности восстановления'],
  'overview.disconnectWarning':['только подключение','останутся без изменений'],
  'config.syncPublicBody':['публичный','любой сможет прочитать'],
  'config.syncCompareRemovals':['удаления','применятся здесь'],
  'config.embeddingSecurity':['текст памяти','не шифруются','HTTPS'],
  'saveAction.place.userCondense':['без сохранения архива'],
  'review.planned':['не будут записаны','подтверждения'],
  'review.historyHint':['не отменит'],
})) {
  for (const phrase of required) if (!translated[key].includes(phrase)) throw new Error(`Missing safety meaning in ${key}: ${phrase}`);
}
console.log(`Mnemon: ${Object.keys(translated).length} / ${Object.keys(reference).length} strings translated and checked`);
