# Permanent Chat Memory

This is the private saved-fact store for the current chat. It is separate from
compaction summaries and Mnemon profile/project memory. The archive resides in
`DSH_HOME/chat-memory/records.sqlite`, outside the model context. The profile's
existing limits remain 50 MiB total fact storage and 16 KiB per fact.

## Atomic Fact Updates

The model-facing `chat_memory` tool supports `remember`, `recall`, `update`, and
`forget`. To revise a fact, recall it first, then provide:

```json
{
  "action": "update",
  "id": "<exact recalled fact ID>",
  "expected_text": "<exact current recalled text>",
  "text": "<complete revised fact>"
}
```

The trusted execution context supplies the chat identity; model arguments cannot
select another chat. The existing SQLite compare-and-swap update preserves ID
and creation time and sets the update timestamp. A conflict, invalid input,
quota failure, or database failure leaves the original record intact.

Never implement replacement by deleting the original and adding a new fact.
After a conflict, recall again and reconcile. After a lost acknowledgement,
recall to check whether the requested new fact is already present before taking
further action. A successful tool response contains `updated: true` and the
unchanged fact ID.

## UI Refresh Protocol

The same authenticated, session-scoped memory HTTP endpoint supports:

- `action: revision`: returns only an opaque decimal-string revision token, no
  facts or private text.
- `action: list, includeRevision: true`: returns a page and its revision from one
  committed SQLite read snapshot.

Successful mutations advance the chat revision in the same transaction as the
fact change. Failed writes, idempotent add replays, and deleting an absent ID do
not advance it. Revisions of unrelated chats do not affect each other. Clients
must compare tokens as strings, not JavaScript numbers.

Revision rows use the existing metadata table. No schema migration or change to
the existing fact quota calculation is required. Older clients can continue to
call list without `includeRevision` and receive the original response shape.

The live panel checks the token after tool activity, on focus/return, and every
three seconds while the facts pane is visible. Unchanged tokens do not reload
fact contents. Hidden pages, inactive panes and other memory modes pause reads;
temporary failures back off to 30 seconds and 401/403 stop automatic retries.

Changed pages are collected from one consistent revision. The panel preserves
loaded depth, follows new tail pages when all facts were already loaded, retains
manual drafts and their original conflict baseline, and anchors scroll. DOM
reconciliation is deferred during text selection. Request cancellation and
generation guards discard stale-session responses. The model tool does not
poll or inject the entire memory store into context.
## Model context snapshot

The current chat can automatically supply a small, read-only selection on a
human turn. Open **Контекст** and expand **Добавлен контекст · chat_memory**
to see exactly what was sent. A repeat with an unchanged selection does not
create a duplicate event. Priority is considered first, then lexical matches
against recent facts and aliases in that priority group. The snapshot is
limited to six entries and 1536 UTF-8 bytes including its JSON envelope. Long
entries share that budget rather than pushing the other entries out; use the
memory tool to look up full entries and links.
Up to two facts that match the current request can each fetch one direct
neighbor from the same chat, even outside the recent-facts window. The snapshot
includes its anchor, relation type and direction. This uses the same budget
and never traverses the neighbor's own links. A revision change between the
fact and link reads suppresses that snapshot instead of mixing revisions.

Use a line starting with `/no-memory` or explicitly write «Не используй мою
память» in the request to suppress automatic chat facts for that turn.
Other chats, folder memory and Mnemon data are never selected by this feature.
Snapshots are omitted from new compaction summaries and redacted in new forks.
Updates and deletion remove the old snapshot from subsequent model input, not
from historical audit rows. Stopping Mnemon's automatic snapshot leaves its
manual tools, tab and records available; it does not rewrite older summaries.

