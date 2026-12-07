import { zstdDecompressSync } from 'node:zlib';

export function decodeSessionLog(bytes, compressed, limit = 512 * 1024 * 1024) {
  if (!compressed) {
    if (bytes.length > limit) throw new Error('private_log_too_large');
    return bytes;
  }
  // Node 24.20 returns only the first concatenated frame; newer Node consumes all.
  const chunks = [];
  let offset = 0, total = 0;
  while (offset < bytes.length) {
    const decoded = zstdDecompressSync(bytes.subarray(offset), { info: true, maxOutputLength: limit - total });
    const consumed = decoded.engine.bytesWritten;
    if (!Number.isSafeInteger(consumed) || consumed <= 0 || consumed > bytes.length - offset) throw new Error('private_log_invalid_frame');
    total += decoded.buffer.length;
    if (total > limit) throw new Error('private_log_too_large');
    chunks.push(decoded.buffer);
    offset += consumed;
  }
  if (!chunks.length) throw new Error('private_log_empty');
  return Buffer.concat(chunks, total);
}
