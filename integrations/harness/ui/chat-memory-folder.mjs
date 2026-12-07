// The scope cannot be supplied as a chat ID to the memory routes.
export function resolveMemoryFolder(ctx, sessionId) {
  const registry = ctx.get('workspaceRegistry');
  const access = ctx.get('remoteAccess');
  if (!registry || access?.allows({ kind:'session', id:sessionId }) === false ||
      registry.archivedSessionIds?.includes(sessionId)) return null;
  const matches = registry.list().filter(folder => folder.sessionIds.includes(sessionId));
  if (matches.length !== 1) return null;
  const { id, title } = matches[0];
  if (typeof id !== 'string' || !/^[a-zA-Z0-9_-]{1,128}$/.test(id) || typeof title !== 'string') return null;
  return { id, title, key:'folder:' + id };
}
