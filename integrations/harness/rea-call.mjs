// Allow Ghidra's 330-second import deadline to return its own diagnostic.
export const REA_CALL_TIMEOUT_MS = 360000;

export function callReaTool(client, name, args, signal) {
  return client.callTool({ name, arguments: args }, { timeout: REA_CALL_TIMEOUT_MS, signal });
}
