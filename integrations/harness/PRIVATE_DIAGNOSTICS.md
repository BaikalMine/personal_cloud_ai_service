# Private Harness Diagnostics

Opt-in flag: `HARNESS_PRIVATE_DIAGNOSTICS=true`. Only the administrative image
enables it. User-mode processes refuse registration even if the flag is set.

The observer listens to new runtime events. It does not scan stored chat history.
The journal includes fixed event names, timestamps, keyed session labels, numeric
token counts, request/chunk durations, context capacity, goal phase/round counts,
and allowlisted stop reasons. Tool activity is recorded without tool names.

Each live model stream counts `reasoning-delta`, `text-delta`, and
`tool-call-delta` chunks as `reasoning_chunks`, `text_chunks`, and
`tool_call_chunks`, saturating at 1e12. Terminal `model_end` and `model_error`
records include these counts and the boolean `finish_seen`. Only `chunk.type`
and, for a finish chunk, `chunk.reason.kind` are inspected, under a best-effort
guard. The last observed finish kind is recorded as `stop` only if allowlisted
(including `max-tokens`); unknown or unreadable kinds are omitted. A finish
marker remains observed even when its reason cannot be read.

These counts distinguish a reasoning-only stream from one with text or tool-call
deltas without examining content. They count chunks, not characters, nonempty
answers, completed tool calls, or executed tools. Zero text/tool-call counts with
positive reasoning counts indicate only the observed chunk types, not intent or
semantic success. An absent finish marker is `finish_seen: false`; consumer
early-close behavior and upstream errors/aborts remain unchanged.

It excludes prompts, messages, reasoning text, tool names/arguments/results,
error messages/stacks, goal descriptions, model names, filenames/paths, titles,
raw chat IDs, media, credentials, and environment contents. Error events record
only a failure/aborted flag or a known stop enum. There is no network transport.

Storage: `$DSH_HOME/private-diagnostics`, mode 0700. A private 32-byte key maps
session identities to stable HMAC labels. Files are mode 0600. The journal rotates
across three files of at most 1 MiB each, without scanning/deleting user files.
The observer is best-effort: storage failure disables diagnostics rather than
interrupting the agent. It does not change existing Harness history retention.

To inspect, run only `/opt/harness/private-diagnostics-report.mjs` inside the
administrative container. The report reconstructs records through the same
strict schema before printing, instead of dumping raw files. Legacy diagnostic
tools which scan persisted sessions reject this mode.

Tests verify prohibited content properties are never accessed, unknown fields
are discarded, labels cannot disclose original identities, rotation and private
file permissions work, symlink targets are not changed, and other users are
excluded. A network-disabled synthetic Harness test exercises real task/model/
compaction events and verifies synthetic content is absent from the journal.
Synthetic stream tests also cover reasoning-only versus text/tool-call deltas,
guarded discriminant reads, finish kinds, and unchanged error/abort/close behavior.

This does not anonymize or erase ordinary chat storage. Server administrators
retain their existing access to the service; this new journal contains no chat
content. It cannot prove whether an answer is semantically correct, but can
distinguish model stop, transport/abort, compaction failure and task/goal state.
