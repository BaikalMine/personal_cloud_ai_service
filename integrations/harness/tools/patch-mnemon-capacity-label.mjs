import { readFile, writeFile } from 'node:fs/promises';
const path = '/opt/mnemon-plugins/node_modules/dsh-mnemon/lib/client.js';
const source = await readFile(path, 'utf8');
const oldText = 'Единственный источник сведений о документах — .mnemon/documents/index.json. Активные документы ограничены 10 МБ; архив в этот лимит не входит. Исходные файлы проекта не изменяются.';
const newText = 'Единственный источник сведений о документах — .mnemon/documents/index.json. Лимит активных документов указан выше; архив в него не входит. Исходные файлы проекта не изменяются.';
if (!source.includes(newText)) {
  if (source.split(oldText).length !== 2) throw new Error('Unexpected Mnemon capacity label');
  await writeFile(path, source.replace(oldText, newText));
}
