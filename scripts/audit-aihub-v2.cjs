const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');

async function main() {
  const source = process.argv[2];
  const previous = process.argv[3];
  const output = process.argv[4];
  if (!source || !previous || !output) throw new Error('source previous output required');
  const body = fs.readFileSync(source);
  const graph = JSON.parse(body);
  const old = JSON.parse(fs.readFileSync(previous));
  const runtime = await (await fetch('http://127.0.0.1:8188/object_info')).json();
  fs.mkdirSync(output, { recursive: true });
  fs.writeFileSync(path.join(output, 'source.json'), body);
  fs.writeFileSync(path.join(output, 'object_info.json'), JSON.stringify(runtime));
  const oldNodes = new Map(old.nodes.map(n => [n.id, n]));
  const links = new Map(graph.links.map(l => [l[0], l]));
  const clientOnly = /^(Note|MarkdownNote|Label \(rgthree\)|Reroute|Fast Groups |SetNode$|GetNode$)/;
  const missing = [...new Set(graph.nodes.map(n => n.type))].filter(t => !runtime[t] && !clientOnly.test(t));
  const changes = graph.nodes.map(n => {
    const p = oldNodes.get(n.id);
    return { id: n.id, type: n.type, title: n.title, change: !p ? 'added' : p.type !== n.type ? 'type' : JSON.stringify(p.widgets_values) !== JSON.stringify(n.widgets_values) ? 'widgets' : 'unchanged' };
  });
  const assets = [];
  const fields = { UNETLoader: 'unet_name', CLIPLoader: 'clip_name', VAELoader: 'vae_name', LoraLoaderModelOnly: 'lora_name', CheckpointLoaderSimple: 'ckpt_name', Sapiens2Loader: 'checkpoint' };
  for (const node of graph.nodes) {
    const field = fields[node.type];
    if (!field) continue;
    const name = node.widgets_values?.[0];
    const choices = runtime[node.type]?.input?.required?.[field]?.[0] ?? [];
    const found = Array.isArray(choices) ? choices.find(c => typeof c === 'string' && c.replaceAll('\\', '/').split('/').at(-1) === name) : undefined;
    assets.push({ node: node.id, type: node.type, name, local: found ?? null, mode: node.mode, strength: node.type === 'LoraLoaderModelOnly' ? node.widgets_values[1] : undefined });
  }
  const dangling = graph.nodes.flatMap(n => (n.inputs ?? []).filter(i => i.link != null && !links.has(i.link)).map(i => ({ node: n.id, field: i.name, link: i.link })));
  const summary = { sha256: crypto.createHash('sha256').update(body).digest('hex'), nodes: graph.nodes.length, links: graph.links.length, groups: graph.groups.length, missing, assets, dangling, changes, removed: old.nodes.filter(n => !graph.nodes.some(p => p.id === n.id)).map(n => ({ id: n.id, type: n.type })) };
  fs.writeFileSync(path.join(output, 'audit.json'), JSON.stringify(summary, null, 2));
  const lines = ['# AIHUB V2 Node Inventory', '', `Source SHA256: ${summary.sha256}`, '', `Nodes: ${summary.nodes}; links: ${summary.links}; groups: ${summary.groups}`, ''];
  for (const node of [...graph.nodes].sort((a, b) => a.id - b.id)) {
    const pos = Array.isArray(node.pos) ? node.pos : Object.values(node.pos);
    const groups = graph.groups.filter(g => pos[0] >= g.bounding[0] && pos[1] >= g.bounding[1] && pos[0] <= g.bounding[0] + g.bounding[2] && pos[1] <= g.bounding[1] + g.bounding[3]).map(g => g.title);
    lines.push(`## ${node.id}: ${node.title || node.type}`, '', `Class: ${node.type}; mode: ${node.mode}; groups: ${groups.join(' / ')}`, '', '```json', JSON.stringify(node.widgets_values ?? [], null, 2), '```', '');
    for (const input of node.inputs ?? []) {
      const link = links.get(input.link);
      lines.push(`- ${input.name}: ${link ? `${link[1]}:${link[2]} (${link[5]})` : input.link == null ? 'unconnected' : 'BROKEN LINK'}`);
    }
    lines.push('');
  }
  fs.writeFileSync(path.join(output, 'nodes.md'), lines.join('\n'));
  console.log(JSON.stringify({ ...summary, changes: changes.filter(c => c.change !== 'unchanged'), assets: assets.filter(a => !a.local) }, null, 2));
}
main().catch(e => { console.error(e.message); process.exitCode = 1; });
