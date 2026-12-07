import { mkdtemp, open, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve, dirname, basename } from 'node:path';

export async function executeLargeBash(executor, spec) {
  const parent = resolve(tmpdir());
  let directory;
  async function cleanup() {
    if (!directory) return;
    if (dirname(directory) !== parent || !basename(directory).startsWith('dsh-command-')) throw new Error('invalid_command_cleanup_path');
    await rm(directory, { recursive: true, force: true });
  }
  try {
    const process = await executor.executeArgv(spec, async signal => {
      signal.throwIfAborted();
      directory = await mkdtemp(join(parent, 'dsh-command-'));
      const path = join(directory, 'command.sh'), file = await open(path, 'wx', 0o600);
      try { await file.writeFile(spec.command); await file.sync(); } finally { await file.close(); }
      signal.throwIfAborted();
      return ['bash', '-c', 'dsh_command_file=$1; shift; source "$dsh_command_file"', 'bash', path];
    });
    void process.done.then(cleanup, cleanup).catch(() => {});
    return process;
  } catch (error) { await cleanup(); throw error; }
}
