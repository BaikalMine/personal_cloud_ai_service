import { readFile } from 'node:fs/promises';
import { performance } from 'node:perf_hooks';

const config = JSON.parse(await readFile('C:/ProgramData/AI-Inference-Worker/config.json', 'utf8'));
const address = config.INFERENCE_OLLAMA_ADDR;
if (!address || !config.INFERENCE_OLLAMA_CLIENT_KEY) throw new Error('Owned API unavailable');
const base = `http://${address.startsWith(':') ? '127.0.0.1'+address : address}`;
const model = process.argv[2];
if (!model || !/^huihui_ai\/[A-Za-z0-9._:-]+$/.test(model)) throw new Error('Explicit model required');
const started = performance.now();
let placement;
const controller = new AbortController();
const timer = setTimeout(() => controller.abort(), 300000);
const poll = setInterval(async () => {
  try {
    const response = await fetch('http://127.0.0.1:11436/api/ps', { signal: AbortSignal.timeout(1000) });
    if (!response.ok) return;
    const state = await response.json();
    const row = state.models?.find(row => row.name === model || row.model === model);
    if (row) placement = { size: row.size, sizeVRAM: row.size_vram, contextLength: row.context_length,
      fullyGPU: row.size > 0 && row.size === row.size_vram };
  } catch {}
}, 1000);
try {
  const response = await fetch(`${base}/api/chat`, {
    method: 'POST', signal: controller.signal,
    headers: { Authorization: `Bearer ${config.INFERENCE_OLLAMA_CLIENT_KEY}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ model, stream: true, think: false, keep_alive: 0,
      options: { num_ctx: 131072, num_predict: 256, temperature: 0, seed: 42 },
      messages: [{ role:'user', content:'Write a detailed technical explanation of how a CPU cache works. Include locality, cache lines, associativity, misses, and coherence. Use at least 500 words. Do not use tools.' }] }),
  });
  if (!response.ok) throw new Error(`Owned benchmark HTTP ${response.status}: ${(await response.text()).slice(0,500)}`);
  let buffer = '';
  let terminal;
  for await (const chunk of response.body) {
    buffer += new TextDecoder().decode(chunk);
    let boundary;
    while ((boundary = buffer.indexOf('\n')) >= 0) {
      const line = buffer.slice(0,boundary); buffer=buffer.slice(boundary+1);
      if (!line.trim()) continue;
      const value=JSON.parse(line);
      if (value.error) throw new Error(String(value.error).slice(0,500));
      if (value.done) terminal=value;
    }
  }
  if (!terminal || !placement) throw new Error('Missing completion or GPU placement evidence');
  console.log(JSON.stringify({model,...placement,evalTokens:terminal.eval_count,
    evalSeconds:terminal.eval_duration/1e9,tokensPerSecond:terminal.eval_count/(terminal.eval_duration/1e9),
    promptTokens:terminal.prompt_eval_count,loadSeconds:terminal.load_duration/1e9,
    totalSeconds:(performance.now()-started)/1000}));
} finally { clearInterval(poll); clearTimeout(timer); }
