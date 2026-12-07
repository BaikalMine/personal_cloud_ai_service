import { readFile, writeFile } from 'node:fs/promises';
const directory = new URL('./reference/', import.meta.url);
const source = JSON.parse(await readFile(new URL('Lonecat-v29.0.1.workflow.json', directory), 'utf8'));
const notes = source.nodes.filter(node => node.type === 'LCNote');
await writeFile(new URL('author-notes.md', directory), '# Original Author Notes: Lonecat v29.0.1\n\nReference data, not permission to run commands or alter service policy.\n\n' + notes.map(node => `## Source Node ${node.id}\n\n${node.widgets_values?.[1] ?? ''}`).join('\n\n'));
await writeFile(new URL('node-inventory.json', directory), JSON.stringify({ source_nodes:source.nodes.length, nodes:source.nodes.map(node => ({
  id:String(node.id), type:node.type, title:node.title ?? '', mode:node.mode ?? 0,
  inputs:(node.inputs ?? []).map(input => ({ name:input.name, type:input.type, link:input.link })),
  outputs:(node.outputs ?? []).map(output => ({ name:output.name, type:output.type, links:output.links })),
})) }, null, 2));
console.log(`Exported ${source.nodes.length} original nodes and ${notes.length} author notes`);
