# Permanently delete one archived session

Draft for DeepSeek Harness Discussions. Not submitted. Upstream
[CONTRIBUTING.md](https://github.com/deepseek-ai/deepseek-harness/blob/master/CONTRIBUTING.md)
says external pull requests are not currently accepted. Prefer continuing
[discussion #3075](https://github.com/deepseek-ai/deepseek-harness/discussions/3075)
over opening a duplicate. See also
[the earlier session.delete proposal](https://github.com/deepseek-ai/deepseek-harness/discussions/2772).

## Reproduction

On Harness 0.2.2-rc.1, create two test chats in one workspace, then archive
one. In an isolated Harness instance the archived session still appeared in
the native session inventory with `agentAvailable: true` and `running: false`.
Unarchiving succeeded. Archive therefore does not prove that a session's
writer is closed. No real data was deleted in this experiment.

## Proposed behavior

- Offer **Delete permanently** in the menu of an archived session only. Show
  its name and require explicit confirmation. No bulk or automatic deletion
  in the initial change.
- Expose a user-facing, authorized host operation; do not expose it as an
  agent tool. Verify archive state again on the host. Reject active turns,
  subagents, or other work rather than cancelling them implicitly.
- Serialize deletion with archive/restore and admission for the same ID.
  Dispose an idle but resident agent through its owned lifecycle handle.
  Wait for the writer to close; on failure do not remove storage.
- Add a persistence-owned delete operation instead of deriving paths in the
  UI or plugin. JSONL should remove all committed generations for the
  selected ID, and SQLite should remove only the selected session and its
  owned rows. Fail closed on an unknown layout or identity.
- Reconcile workspace membership, archive/pin records, projection cache
  and search index. Publish removal only after durable success. Recovery
  after partial failure must be idempotent and never make an incomplete
  deletion appear successful.
- Preserve shared workspace files, shared attachments, independent forks,
  and other sessions. Do not promise removal from backups or secure
  erasure of physical media. Gateway-only chat memory requires its own
  session-scoped cleanup; it is not an upstream Harness feature.

## Acceptance checks

Use synthetic sessions and a temporary profile. Cover cold and idle-resident
archives, an active session, a non-archived session, confirmation cancellation,
a concurrent restore/resume, a close or persistence failure, and a second
delete attempt. Verify deletion stays effective after restart and that
another session in the same workspace remains readable and restorable.
Exercise both supported persistence backends and the mobile Web menu.

## Existing work

[Archive Manager v1.3.1](https://github.com/MichengAI/dsh-archive-manager/releases/tag/v1.3.1)
documents support for 0.2.2-rc.1. Its
[host implementation](https://github.com/MichengAI/dsh-archive-manager/blob/v1.3.1/src/workspace.ts#L893)
is useful prior art, but the live path flushes and detaches the session
store entry rather than requiring successful agent disposal, then
continues after flush/detach exceptions. It also has different cleanup
scope, including subagent transcripts. Do not adopt that path unchanged
for Gateway production.
