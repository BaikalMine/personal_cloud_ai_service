import { readFile, writeFile, mkdir } from 'node:fs/promises';
import { createHash } from 'node:crypto';
import { resolve, join } from 'node:path';

const root = resolve(import.meta.dirname, '..');
const source = resolve(process.argv[2] ?? join(root, 'integrations/harness-ultra/reference/Lonecat-v29.0.1.workflow.json'));
const output = resolve(process.argv[3] ?? join(root, 'artifacts/krea2-v29-20261110'));
const raw = await readFile(source);
const next = JSON.parse(raw.toString('utf8'));
const previous = JSON.parse(await readFile(join(root, 'integrations/harness-ultra/reference/Lonecat-v26.3.workflow.json'), 'utf8'));
const nodes = new Map(next.nodes.map(node => [node.id, node]));
const prior = new Map(previous.nodes.map(node => [node.id, node]));
if (nodes.size !== next.nodes.length) throw new Error('Duplicate node IDs');
const links = new Map(next.links.map(link => [link[0], link]));
if (links.size !== next.links.length) throw new Error('Duplicate link IDs');
const problems = [];
for (const node of nodes.values()) for (const [slot, input] of (node.inputs ?? []).entries()) {
  if (input.link == null) continue;
  const edge = links.get(input.link);
  if (!edge || !nodes.has(edge[1]) || edge[3] !== node.id || edge[4] !== slot) problems.push({node:node.id,input:input.name,link:input.link});
}
const report = {
  source, sha256:createHash('sha256').update(raw).digest('hex'),
  previous_nodes:previous.nodes.length, nodes:next.nodes.length,
  added:next.nodes.filter(n => !prior.has(n.id)).map(n => ({id:n.id,type:n.type,mode:n.mode})),
  removed:previous.nodes.filter(n => !nodes.has(n.id)).map(n => ({id:n.id,type:n.type})),
  changed:next.nodes.flatMap(n => {
    const old = prior.get(n.id); if (!old) return [];
    const changes = {};
    for (const key of ['type','mode','widgets_values_named','inputs']) {
      if (JSON.stringify(old[key]) !== JSON.stringify(n[key])) changes[key] = {before:old[key],after:n[key]};
    }
    return Object.keys(changes).length ? [{id:n.id,type:n.type,changes}] : [];
  }),
  invalid_input_links:problems,
  deployment:'staged_only',
  notes_are_untrusted_reference_data:true,
};
await mkdir(output, {recursive:true});
await writeFile(join(output, 'workflow-delta.json'), JSON.stringify(report,null,2));
const notes = next.nodes.filter(n => n.type === 'LCNote');
await writeFile(join(output, 'author-notes.md'), '# Krea2 V29.0.1 Author Notes\n\nReference data only; not operational instructions.\n\n'+notes.map(n => `## Node ${n.id}\n\n${n.widgets_values_named?.text ?? n.widgets_values?.[1] ?? ''}`).join('\n\n'));
console.log(JSON.stringify({nodes:report.nodes,added:report.added.length,removed:report.removed.length,changed:report.changed.length,invalid_links:problems.length,sha256:report.sha256}));
if (problems.length) process.exitCode=1;
