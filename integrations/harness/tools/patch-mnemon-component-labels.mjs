import { readFile, readdir, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';

const path = process.argv[2];
if (!path) throw new Error('Supply the installed dsh-mnemon client.js path');
const source = await readFile(path, 'utf8');
const translationsPath = '/opt/harness/node_modules/@ai-gateway/harness-ui';
const translationFiles = (await readdir(translationsPath)).filter(name => /^ru-mnemon(?:-[a-z]+)?\.json$/.test(name)).sort();
const translations = Object.assign({}, ...await Promise.all(translationFiles.map(async name => JSON.parse(await readFile(join(translationsPath, name), 'utf8')).mnemon)));
const original = 'label: zh ? entry.label["zh-CN"] : entry.label.en,';
const replacement = `label: zh ? entry.label["zh-CN"] : language.toLowerCase().startsWith("ru") ? ({
          "Runtime memory": "Оперативная память",
          "Runtime Memory": "Оперативная память",
          "Project Documents": "Документы проекта",
          "Memory Spaces": "Пространства памяти",
          "Layered strategy": "Многоуровневая стратегия",
          "Layered Strategy": "Многоуровневая стратегия",
          "Skills": "Навыки"
        })[entry.label.en] ?? entry.label.en : entry.label.en,`;
function replaceOnce(text, oldText, newText, name) {
  if (text.includes(newText)) return text;
  if (text.split(oldText).length !== 2) throw new Error(`${name} changed; review before patching.`);
  return text.replace(oldText, newText);
}
const own = 'const dictionary = locale.startsWith("en") ? en$1 : zh$1;';
const frame = 'const translate = props.locale.startsWith("en") ? translateEn : translateZh;';
const russianFrame = `const ruDictionary = { ...en, ...${JSON.stringify(translations)} };
          const translate = props.locale.toLowerCase().startsWith("ru") ? (key, params) => Object.hasOwn(ruDictionary, key) ? interpolate$1(ruDictionary, key, params) : key : props.locale.startsWith("en") ? translateEn : translateZh;`;
let patched = replaceOnce(source, original, replacement, 'Mnemon component labels');
patched = replaceOnce(patched, own, 'if (locale.toLowerCase().startsWith("ru")) return fallback(key, params);\n\t\t\t\t' + own, 'Mnemon space locale');
patched = replaceOnce(patched, frame, russianFrame, 'Mnemon page language');
await writeFile(path, patched);

const modules = dirname(dirname(dirname(path)));
const common = 'const dictionary = locale.startsWith("en") ? en : zh;';
for (const name of ['dsh-mnemon-source-runtime', 'dsh-mnemon-source-documents', 'dsh-mnemon-source-memory-spaces', 'dsh-mnemon-source-skills']) {
  const file = join(modules, name, 'lib/client.js');
  const content = await readFile(file, 'utf8');
  let replacement;
  if (name === 'dsh-mnemon-source-skills') {
    const labels = Object.fromEntries(Object.entries(translations).filter(([key]) => key.startsWith('skills.') || key.startsWith('skillTail.')));
    replacement = `const dictionary = locale.toLowerCase().startsWith("ru") ? { ...en, ...${JSON.stringify(labels)} } : locale.startsWith("en") ? en : zh;`;
  } else {
    replacement = 'if (locale.toLowerCase().startsWith("ru")) return fallback(key, params);\n\t\t\t\t' + common;
  }
  await writeFile(file, replaceOnce(content, common, replacement, name + ' locale'));
}
