const fs = require('node:fs');
const path = require('node:path');
const output = path.resolve(process.argv[2]);
const graph = JSON.parse(fs.readFileSync(path.join(output, 'source.json')));
const info = JSON.parse(fs.readFileSync(path.join(output, 'object_info.json')));
const changes = [];
const find = (type, field, file) => {
  const entry = info[type]?.input?.required?.[field]?.[0];
  return Array.isArray(entry) ? entry.find(n => typeof n === 'string' && n.replaceAll('\\', '/').split('/').at(-1) === file) : null;
};
for (const node of graph.nodes) {
  const field = { UNETLoader: 'unet_name', CLIPLoader: 'clip_name', VAELoader: 'vae_name', LoraLoaderModelOnly: 'lora_name', CheckpointLoaderSimple: 'ckpt_name' }[node.type];
  if (!field) continue;
  const before = node.widgets_values[0];
  let name = find(node.type, field, before);
  if (!name && node.type === 'UNETLoader' && before === '10Eros_Max_h3_TURBO-hybrid_beta5.safetensors') name = find(node.type, field, '10Eros_Max_h3_TURBO-hybrid_beta5_int8.safetensors');
  if (!name && node.id === 1503) name = find('UNETLoader', 'unet_name', 'flux2Klein_9b.safetensors');
  if (!name && node.id === 1502) {
    name = find('CLIPLoaderGGUF', 'clip_name', 'Qwen3-8B-abliterated-bf16.gguf');
    if (name) { node.type = 'CLIPLoaderGGUF'; node.widgets_values = [name, 'flux2']; node.properties['Node name for S&R'] = node.type; }
  }
  if (name) { node.widgets_values[0] = name; if (name !== before) changes.push({ id: node.id, before, after: name }); }
  if (node.type === 'LoraLoaderModelOnly' && (node.id === 1341 || !name || node.widgets_values[1] === 0)) {
    node.mode = 4;
    node.widgets_values[1] = 0;
    changes.push({ id: node.id, action: 'optional LoRA bypassed' });
  }
}
// A bypassed optional loader must remain bypassed after group mode switches.
// Remove it from the executable chain while retaining its configuration in notes.
const bypassed = graph.nodes.filter(n => n.type === 'LoraLoaderModelOnly' && n.mode === 4);
for (const n of bypassed) {
  const incoming = graph.links.find(l => l[0] === n.inputs.find(i => i.name === 'model')?.link);
  if (!incoming) throw new Error(`LoRA ${n.id} has no model source`);
  for (const l of graph.links.filter(l => l[1] === n.id)) { l[1] = incoming[1]; l[2] = incoming[2]; }
  graph.links = graph.links.filter(l => l[4] !== undefined && l[3] !== n.id);
  n.type = 'Note'; n.title = `Optional LoRA ${n.id}`; n.widgets_values = [JSON.stringify({ name: n.widgets_values[0], strength: 0, original: n.id })]; n.inputs = []; n.outputs = []; n.mode = 0;
}
for (const n of graph.nodes) {
  for (const i of n.inputs ?? []) if (i.link != null && !graph.links.some(l => l[0] === i.link)) i.link = null;
  for (let slot = 0; slot < (n.outputs ?? []).length; slot++) n.outputs[slot].links = graph.links.filter(l => l[1] === n.id && l[2] === slot).map(l => l[0]);
}
fs.writeFileSync(path.join(output, 'AIHUB-MiniMaxH3-PhotoCarousel-V2-local.json'), JSON.stringify(graph, null, 2));
fs.writeFileSync(path.join(output, 'local-adaptations.json'), JSON.stringify(changes, null, 2));
console.log(JSON.stringify(changes, null, 2));
