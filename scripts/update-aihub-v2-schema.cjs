const fs = require('node:fs');

(async () => {
  const filename = 'internal/gateway/testdata/aihub_v2_object_info.json';
  const schema = JSON.parse(fs.readFileSync(filename, 'utf8'));
  const response = await fetch(`${process.env.COMFY_URL || 'http://host.docker.internal:8188'}/object_info`);
  if (!response.ok) throw new Error(`ComfyUI schema HTTP ${response.status}`);
  const live = await response.json();
  for (const name of ['UNETLoader', 'CLIPLoader', 'VAELoader', 'TextEncodeQwenImage21', 'ImageScale']) {
    if (!live[name]) throw new Error(`Missing live node ${name}`);
    schema[name] = live[name];
  }
  fs.writeFileSync(filename, JSON.stringify(schema, null, 2) + '\n');
})().catch(error => { console.error(error.message); process.exitCode = 1; });
