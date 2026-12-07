import { setTimeout } from 'node:timers/promises';
export async function callReaTool(client, name, args, signal) {
  if (name === 'binary_session') await setTimeout(22000, undefined, { signal });
  return client.callTool({ name, arguments: args }, { timeout: 360000, signal });
}
