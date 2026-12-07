import { readdir, stat, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { zstdDecompressSync } from 'node:zlib';

if (process.env.HARNESS_PRIVATE_DIAGNOSTICS === 'true') throw new Error('Session-history scans are disabled in private diagnostics mode; use /opt/harness/private-diagnostics-report.mjs');

const root = '/data/dsh/sessions';
const candidates = [];
async function scan(path) {
  for (const entry of await readdir(path, { withFileTypes: true })) {
    const child = join(path, entry.name);
    if (entry.isDirectory()) await scan(child);
    else if (entry.name === 'session.v4.jsonl.zstd') candidates.push({ path: child, mtime: (await stat(child)).mtimeMs });
  }
}
await scan(root);
for (const item of candidates.sort((a, b) => b.mtime - a.mtime).slice(0, 4)) {
  try {
    const data = await readFile(item.path);
    const magic = Buffer.from([0x28, 0xb5, 0x2f, 0xfd]);
    const frames = [];
    for (let at = data.indexOf(magic); at >= 0; at = data.indexOf(magic, at + 4)) frames.push(at);
    let text = '';
    for (let i = 0; i < frames.length; i++) {
      try { text += zstdDecompressSync(data.subarray(frames[i], frames[i + 1])).toString('utf8'); } catch {}
    }
    const rows = text.split('\n').filter(Boolean).map(line => { try { return JSON.parse(line); } catch { return null; } }).filter(Boolean);
    if (item.path.includes('hapi-68fb2a1de1a6679dfe5be77f5f3efc04')) {
      const attempt = rows.filter(row => row.type === 'assistant/attempt').at(-1);
      const finish = attempt?.data?.stream?.find(event => event?.chunk?.type === 'finish');
      console.log(JSON.stringify({ syntheticFailure: finish?.chunk?.reason?.failure }));
    }
    const usage = rows.filter(row => row.type === 'assistant/message' && row.data?.usage).slice(-4).map(row => row.data.usage);
    console.log(JSON.stringify({ usage }));
    if (item === candidates[0]) {
      const attempts = rows.filter(row => row.type === 'assistant/attempt').slice(-3);
      for (const row of attempts) {
        const stream = row.data?.stream;
        console.log(JSON.stringify({ attempt: row.time, streamType: Array.isArray(stream) ? 'array' : typeof stream,
          streamKeys: stream && typeof stream === 'object' && !Array.isArray(stream) ? Object.keys(stream) : [],
          events: Array.isArray(stream) ? stream.map(event => ({ type: event?.type, keys: Object.keys(event || {}),
            chunkKeys: event?.chunk && typeof event.chunk === 'object' ? Object.keys(event.chunk) : [],
            chunkType: event?.chunk?.type, time: event?.time, time0: event?.time0,
            deltaCount: Array.isArray(event?.dt) ? event.dt.length : undefined,
            lastDelta: Array.isArray(event?.dt) ? event.dt.at(-1) : undefined,
            deltaSum: Array.isArray(event?.dt) ? event.dt.reduce((sum, n) => sum + (typeof n === 'number' ? n : 0), 0) : undefined,
            textCount: Array.isArray(event?.texts) ? event.texts.length : undefined,
            reasonKeys: event?.chunk?.reason && typeof event.chunk.reason === 'object' ? Object.keys(event.chunk.reason) : [],
            reasonKind: event?.chunk?.reason?.kind,
            timeout: JSON.stringify(event?.chunk?.reason || {}).includes('stream idle timeout') })) : [] }));
      }
    }
    console.log(JSON.stringify({ mtime: new Date(item.mtime).toISOString(), rows: rows.length,
      frames: frames.length, recent: rows.slice(-25).map(row => ({ type: row.type, time: row.time,
        dataKeys: row.data && typeof row.data === 'object' ? Object.keys(row.data) : [],
        status: typeof row.data?.status === 'string' ? row.data.status : undefined })) }));
  } catch { console.log(JSON.stringify({ mtime: new Date(item.mtime).toISOString(), unreadable: true })); }
}
