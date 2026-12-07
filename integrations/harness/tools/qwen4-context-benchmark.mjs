import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { freemem, totalmem } from 'node:os';
import { setTimeout as sleep } from 'node:timers/promises';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const config = JSON.parse(await readFile('C:/ProgramData/AI-Inference-Worker/config.json', 'utf8'));
const local = new URL(`http://${config.INFERENCE_MODEL_ADDR}`);
const gateway = new URL(`http://${config.INFERENCE_OLLAMA_ADDR.startsWith(':') ? '127.0.0.1' : ''}${config.INFERENCE_OLLAMA_ADDR}`);
if (local.hostname !== '127.0.0.1' || gateway.hostname !== '192.168.1.86' ||
    config.INFERENCE_MODEL_FLASH_ATTENTION !== 'true' || config.INFERENCE_MODEL_KV_CACHE_TYPE !== 'q8_0' ||
    !config.INFERENCE_OLLAMA_CLIENT_KEY) throw Error('Unexpected owned benchmark runtime');

const name = 'qwen4-uncensored:35b-a3b-q6-k';
const cases = { '128k': [name, 131072], '256k': [name, 262144], '512k': [name, 524288], '1m': [name, 1048576] };
const long = process.argv.includes('--long');
const order = process.argv.slice(2).filter(label => label !== '--long');
if (order.length < 1 || order.some(label => !Object.hasOwn(cases, label))) throw Error('Use [--long] 128k 256k 512k 1m');
const task = 'Write a detailed technical explanation of CPU caches for a computer science student. Cover locality, cache lines, associativity, misses and coherence. Use at least 500 words. Do not use any tools.';
function syntheticCorpus() {
  const words = 'the and of to in a is for that was on with as at by from this we are or can will has not do an you they more what use each over made only new day time work area system data point case small large close open way list group word part type form name text value number line page right left'.split(' ');
  let state = 0xc07e57;
  return Array.from({ length: 100000 }, () => {
    state = (Math.imul(state, 1664525) + 1013904223) >>> 0;
    return words[(state >>> 16) % words.length];
  }).join(' ');
}
const prompt = long ? `Ignore this synthetic word list. Follow the task after END CORPUS.\nBEGIN CORPUS\n${syntheticCorpus()}\nEND CORPUS\n${task}` : task;
const promptSHA256 = createHash('sha256').update(prompt).digest('hex');
const settings = { num_predict: 192, temperature: 0, seed: 42 };
const windowsSample = `
$ErrorActionPreference='Stop'
$p=@(Get-Process -Name 'llama-server' -ErrorAction SilentlyContinue)
if($p.Count -gt 1){throw 'Ambiguous llama-server'}
$d=$null;$s=$null
if($p.Count -eq 1){try {
  $id0=$p[0].Id
  $m=Get-CimInstance Win32_PerfFormattedData_GPUPerformanceCounters_GPUProcessMemory -Filter "Name LIKE 'pid_${'$'}{id0}_%'"
  if($m){$d=($m|Measure-Object -Property DedicatedUsage -Sum).Sum;$s=($m|Measure-Object -Property SharedUsage -Sum).Sum}
} catch {}}
[ordered]@{pid=$p.Id|Select-Object -First 1;resident=$p.WorkingSet64|Select-Object -First 1;private=$p.PrivateMemorySize64|Select-Object -First 1;dedicated=$d;shared=$s}|ConvertTo-Json -Compress
`;
const pwsh = process.env.QWEN_BENCH_PWSH;
if (!pwsh) throw Error('Set QWEN_BENCH_PWSH to the current PowerShell executable');

async function placement(model) {
  let response;
  try { response = await fetch(new URL('/api/ps', local), { signal: AbortSignal.timeout(800), redirect: 'error' }); }
  catch { return; }
  if (!response.ok) return;
  const { models } = await response.json();
  return models?.find(row => row.name === model || row.model === model);
}

async function sample(model) {
  const options = { timeout: 5000, windowsHide: true };
  const ramUsed = totalmem() - freemem();
  const [gpu, process, runtime] = await Promise.allSettled([
    exec('nvidia-smi', ['--query-gpu=memory.used,utilization.gpu', '--format=csv,noheader,nounits'], options),
    exec(pwsh, ['-NoProfile', '-NonInteractive', '-Command', windowsSample], options),
    placement(model),
  ]);
  const g = gpu.status === 'fulfilled' && gpu.value.stdout.trim().match(/^(\d+),\s*(\d+)$/);
  return {
    ramUsed, gpuMiB: g ? Number(g[1]) : null, gpuPct: g ? Number(g[2]) : null,
    runner: process.status === 'fulfilled' ? JSON.parse(process.value.stdout) : null,
    runtime: runtime.status === 'fulfilled' ? runtime.value : null,
  };
}

const peak = (rows, get) => {
  const values = rows.map(get).filter(Number.isFinite);
  return values.length ? Math.max(...values) : null;
};

async function benchmark(label) {
  const [model, expectedContext] = cases[label];
  let baseline, response, started;
  for (let attempt = 0; attempt < 18; attempt++) {
    baseline = await sample(model);
    if (baseline.runner && !baseline.runner.pid && !baseline.runtime) {
      started = performance.now();
      const request = fetch(new URL('/api/chat', gateway), {
        method: 'POST', signal: AbortSignal.timeout(long ? 45 * 60 * 1000 : 540000), redirect: 'error',
        headers: { Authorization: `Bearer ${config.INFERENCE_OLLAMA_CLIENT_KEY}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ model, stream: true, think: false, keep_alive: 0,
          options: { ...settings, num_ctx: expectedContext }, messages: [{ role: 'user', content: prompt }] }),
      });
      // Start sampling while waiting for headers, which may arrive only after prefill.
      response = await measure(request, model, expectedContext, baseline, started, label);
      if (response !== 'busy') return response;
    }
    if (attempt === 0) console.log(JSON.stringify({ event: 'waiting_for_gpu', label }));
    await sleep(5000);
  }
  throw Error('No cold GPU window; no other task was interrupted');
}

async function measure(request, model, expectedContext, baseline, started, label) {
  console.log(JSON.stringify({ event: 'started', label, contextRequested: expectedContext, promptSHA256, baselineGPU_MiB: baseline.gpuMiB, baselineRAM_B: baseline.ramUsed }));
  const samples = [];
  let active = true;
  let nextProgress = long ? 30000 : Infinity;
  const monitor = (async () => {
    while (active) {
      const current = await sample(model);
      samples.push(current);
      const elapsedMs = performance.now() - started;
      if (active && elapsedMs >= nextProgress) {
        console.log(JSON.stringify({ event: 'progress', label, elapsedMs, activeContext: current.runtime?.context_length ?? null,
          gpuMiB: current.gpuMiB, runnerResident_B: current.runner?.resident ?? null }));
        nextProgress += 30000;
      }
      if (active) await sleep(long ? 2000 : 900);
    }
  })();
  let firstTextMs, endMs, terminal;
  try {
    const response = await request;
    if (!response.ok) {
      await response.body?.cancel();
      if (response.status === 409) return 'busy';
      throw Error(`Benchmark admission HTTP ${response.status}; no existing request was interrupted`);
    }
    let buffer = '';
    const decoder = new TextDecoder();
    for await (const chunk of response.body) {
      buffer += decoder.decode(chunk, { stream: true });
      let cut;
      while ((cut = buffer.indexOf('\n')) >= 0) {
        const line = buffer.slice(0, cut);buffer = buffer.slice(cut + 1);
        if (!line.trim()) continue;
        const value = JSON.parse(line);
        if (typeof value.error === 'string') {
          const reason = /memory|allocat/i.test(value.error) ? 'runtime memory error' : 'runtime generation error';
          throw Error(reason);
        }
        if (firstTextMs === undefined && value.message?.content?.length) firstTextMs = performance.now() - started;
        if (value.done) {
          endMs = performance.now() - started;
          const { eval_count, eval_duration, prompt_eval_count, prompt_eval_duration, load_duration, total_duration, done_reason } = value;
          terminal = { eval_count, eval_duration, prompt_eval_count, prompt_eval_duration, load_duration, total_duration, done_reason };
        }
      }
    }
  } finally { active = false; await monitor; }
  const evidence = samples.findLast(row => row.runtime && row.runtime.context_length === expectedContext);
  if (!terminal || firstTextMs === undefined || !evidence || !(terminal.eval_duration > 0) || !(terminal.eval_count > 0)) {
    throw Error('Missing stream timings or matching active context sample');
  }
  const loaded = samples.filter(row => row.runtime?.context_length === expectedContext);
  console.log(JSON.stringify({
    event: 'result', label, context: evidence.runtime.context_length, promptSHA256,
    promptTokens: terminal.prompt_eval_count, outputTokens: terminal.eval_count, outputLimit: settings.num_predict,
    ttftMs: firstTextMs, terminalMs: endMs, timing: terminal,
    tokensPerSecond: terminal.eval_count / (terminal.eval_duration / 1e9),
    sampleCount: loaded.length, baselineGPU_MiB: baseline.gpuMiB, baselineRAM_B: baseline.ramUsed,
    peakGPU_MiB: peak(loaded, s => s.gpuMiB), peakRAM_B: peak(loaded, s => s.ramUsed),
    peakRunnerResident_B: peak(loaded, s => s.runner?.resident), peakRunnerPrivate_B: peak(loaded, s => s.runner?.private),
    peakRunnerDedicated_B: peak(loaded, s => s.runner?.dedicated), peakRunnerShared_B: peak(loaded, s => s.runner?.shared),
    ollamaSize_B: evidence.runtime.size, ollamaVRAM_B: evidence.runtime.size_vram,
  }));
  return terminal.prompt_eval_count;
}

let promptTokens;
let failures = 0;
for (const label of order) {
  try {
    const count = await benchmark(label);
    if (long && (count < 90000 || count > 110000)) throw Error(`Unexpected long input size: ${count} tokens`);
    if (promptTokens !== undefined && count !== promptTokens) throw Error(`Input token count changed: ${promptTokens} vs ${count}`);
    promptTokens = count;
  } catch (error) {
    failures++;
    console.log(JSON.stringify({ event: 'failed', label, reason: error.message, code: error.cause?.code }));
  }
  await sleep(7000);
}
if (failures) process.exitCode = 1;
