# Persistent Chat Memory Graph

## Boundaries

The canonical store is `<DSH_HOME>/chat-memory/records.sqlite` on the existing
Harness persistent storage. Facts are scoped to one trusted executing session.
The 50 MiB budget is per account store, shared by facts, search aliases and
relationships. It is a serialized-data budget, not a bound on SQLite file size.
No GPU, provider, miner or external service is involved in these operations.

Three destinations remain independent:

| Destination | Scope | Purpose |
| --- | --- | --- |
| `chat_memory` | One chat | Explicitly saved, durable facts and their links |
| Compaction summary | One chat's history checkpoint | Working summary; not canonical saved facts |
| Mnemon | Existing profile/project scopes | Existing plugin storage and tools, unchanged |

There are no cross-chat, cross-account or Mnemon graph edges. The HTTP adapter
resolves sessions inside the authenticated Harness instance. Tool calls take
session identity from `exec.agent.session.id`, never model-supplied arguments.

## Data Model

A **node** is the existing saved fact: UUID, original text, creation time,
optional update time and optional aliases. Its ID survives atomic edits. Text
is at most 16 KiB UTF-8. Keep one independently useful claim per node; splitting
or merging existing facts is never an automatic migration.

Optional `sources` descriptors record observed provenance, not copied chapters.
Up to four per fact, at most 4 KiB serialized combined: workspace-relative `file`,
optional `chapter`, 1-based `line_from`/`line_to`, short exact `anchor` (512 UTF-8
bytes), and optional observed file `sha256`. Paths are metadata only, never
automatically resolved, executed or fetched. The `chat_memory` tool also
accepts absolute paths inside the configured Harness workspace (usually
`/workspace/`) and stores them as relative. Traversal, URLs, and absolute paths
outside that root are rejected. Line positions are historical hints: after file edits the model must
re-read the relevant source and relocate the chapter/anchor. Hashes are not
invented or treated as current-file verification. Missing/expired files do not
delete facts. Source notes are visible on entries and focused nodes without
loading chapter contents or spending GPU time.

Aliases are retrieval hints, not additional assertions. Up to 12 unique trimmed
strings, each at most 80 UTF-8 bytes, are stored in the fact JSON. They can hold
faithful translated names and synonyms. Omitting aliases in an update preserves
them; an explicit empty array clears them. Existing facts are not rewritten or
translated in the background.

An **edge** is a separate durable record: UUID, source UUID, target UUID, type,
optional note (256 UTF-8 bytes), creation time. Both nodes must exist in the same
session. SQLite composite foreign keys enforce this boundary.

| Type | Meaning of A -> B |
| --- | --- |
| `related` | Symmetric association; endpoints are canonicalized |
| `supports` | A supplies supporting information for B |
| `contradicts` | A contradicts B; neither is silently discarded |
| `depends_on` | A depends on B |
| `updates` | A supersedes/amends B without deleting B |
| `part_of` | A is a component of B |

Directed relations stay directed even if two nodes have an opposite relation.
The graph is not a task scheduler or a DAG: a link cannot mark a goal complete,
authorize an action or decide which contradictory claim is true. It is evidence
for retrieval, not a new source of truth. Link notes and facts remain untrusted
content, not system instructions.

## Transactions And Revisions

All writes use SQLite transactions with full synchronous durability. Fact
updates require exact `expected_text` compare-and-swap; they never implement
replacement by deleting the old node. Links survive text updates. Deleting a
fact removes its incident links in the same transaction. Explicit metadata edits
also require `expected_aliases`/`expected_sources` (or empty arrays if absent), so
two helpers cannot overwrite each other's metadata even when text is unchanged.
Omitted metadata remains unchanged. Deleting a link keeps
both facts. Repeated identical link creation is idempotent; a different note on
the same source/type/target conflicts instead of silently overwriting evidence.

Every meaningful fact or edge change increments a chat revision. Read pages and
graph details use snapshot revisions. A stale continuation fails with
`chat_memory_conflict`; restart reading rather than mixing old and new pages.
No-op writes do not increment revisions. Existing records-only databases gain
the relationship table without changing facts or revisions. No private data
backfill is needed.

This is not immutable fact version history. Stable IDs and CAS protect current
facts; they do not promise restoration of every historical fact revision.

## Retrieval

1. `recall` with `query` and optional `queries` finds lexical candidates.
   Unicode/case/yo-e normalization, phrase matching, reordered terms and
   conservative word prefixes replace the former exact-substring-only filter.
   Canonical text and aliases are scored separately; aliases cannot change text.
2. `queries` supplies up to four faithful alternative-language/synonym queries.
   This is not automatic translation or multilingual embeddings.
3. A zero-match first page explicitly returns `mode: browse_fallback` and
   unfiltered facts, with a warning that they are not search matches. Absence of
   English words does not establish absence of a Russian fact.
4. `recall` without a query reads all facts page by page in stable creation
   sequence. Follow `next_cursor` until null. There is no hidden latest-30 cap.
5. `related` with a fact ID reads its incoming and outgoing links and bounded
   neighbor previews. Follow its own cursor for more links. Use `recall` with
   `id` for full node text before relying on a preview.

Fact pages contain whole records, at most 50 and 112 KiB of serialized record
data. Opaque cursors bind to chat, query, mode and revision. A large memory is
not injected into the model context wholesale. Candidate selection retains only
one page plus lookahead during a snapshot scan. Graph pages contain at most 20
incident edges and previews of at most 240 code points. Traversal is one hop per
call; it never recursively floods context through cycles.

Indexes on `(session, from_id, seq)` and `(session, to_id, seq)` make neighbor
lookups local. This can avoid repeated full-memory reads after finding the first
node. It does not make first-node lexical scans constant-time or guarantee lower
LLM latency. Semantic embeddings, automatic graph inference and automatic
conflict resolution are deliberately not part of this implementation.

## Interfaces

The existing `chat_memory` tool adds `link`, `unlink`, `related`, paged `recall`,
exact-ID reads and aliases. Existing remember/update/forget actions remain.
Required model guidance explains scopes, language mismatch fallback, cursors,
relationship directions and explicit atomic updates.

The same authenticated memory HTTP route adds `get`, `graph`, `link`, `unlink`.
No second unauthenticated memory server is introduced. Existing list/update
clients remain compatible. Facts has Entries/Links views; Summary/Mnemon remain
separate destinations. Nodes use the existing Markdown renderer. Removing an
edge requires confirmation. Hidden graph panes stop their polling; live reads
use revision checks and cancellation, and never automatically replay writes.

## Verification And Release

Tests use only synthetic sessions, facts and directories. Never inspect a real
chat to validate this feature. Linux SQLite tests cover durability, migration,
scope, constraints, quotas, revisions, CAS, cleanup and pagination. Reader/tool/
HTTP tests cover bounded complete reads, fallback, aliases, cursor isolation and
malformed requests. Browser checks exercise native theme/primitives on mobile
and desktop with mocked synthetic HTTP, not a live account.

This work is staging-only until an explicit production deployment instruction.
Mnemon data/configuration, real memories, models and GPU scheduling are untouched.

## Using Memory During Work

The required `gateway:chat-memory-workflow` context defines when to retrieve,
verify, update and link facts. It distinguishes confirmed events from hypotheses,
plans, rumours and attributed beliefs. It does not authorize automatic private
content archiving or revive paused/completed goals.

A required live inventory context exposes only current-chat fact/link counts and
the SQLite revision, never record content or IDs. Before each admitted agent step
a scoped lifecycle hook refreshes this inventory; native prompt admission then
refreshes the required runtime context. Compaction cannot permanently suppress it.
The same slot is replaced, not appended as artificial chat messages. Empty facts
are explicitly distinct from original chat history and Mnemon. An unavailable,
cancelled or malformed inventory is unconfirmed, never reported as empty.

The inventory uses an at-most-50ms SQLite busy wait, rather than the five-second
write timeout. Errors cannot fail the agent step or leak filesystem details.
There are no timers, inference calls, automatic tool replays or background memory
writes. Only the executing session is read; helpers do not inherit another chat's
memory unless the delegating agent supplies task-relevant facts explicitly.

Synthetic protocol evaluations check observable tool evidence and ordering, not
literary quality, semantic truth or actual LLM compliance. They are regression
checks, not a substitute for a separate consented model-inference benchmark.
