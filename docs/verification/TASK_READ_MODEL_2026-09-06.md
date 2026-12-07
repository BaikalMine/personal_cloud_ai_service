# F07: owner-scoped task read model

Status: read-only API implemented and verified locally. This is a bounded
part of F07, not a completed common task section or a production rollout.

## Delivered contract

`GET /api/tasks` on the public Gateway listener requires authentication and the
existing quick-generation and/or LoRA-training access. Administrators see only
their own jobs. The request cannot select an owner or grant itself source access.
Jobs from unavailable source families are excluded in every SQL union branch.

Query parameters (one value per parameter):

- `kind`: empty/all, `generation`, `lora_training`, `lora_caption`.
- `state`: a native source state; no lossy common state machine is introduced.
- `search`: literal case-insensitive substring of a public ID or available plain
  model/training/dataset name, up to 200 Unicode characters. `%` and `_` are not
  SQL patterns. Stored prompts are not decrypted for search.
- `from`, `before`: RFC3339 timestamps, inclusive lower/exclusive upper creation
  boundary. Equivalent UTC offsets normalize to the same cursor binding.
- `limit`: 1-100, default 40.
- `cursor`: continuation supplied by the response. Malformed queries, duplicate
  parameters, unknown parameters and incompatible cursors return 400.

The response contains `schema_version: 1`, `tasks`, `total`, `revision` and
`next_cursor`. Total counts the whole filtered result, not just the remainder
after the cursor. Empty results use an empty array. Responses are `private,
no-store`; there is no shared/public caching or new event stream.

Rows retain source kind/ID, name, native state, stage/status, creation/update
timestamps and source-specific finished/expiry timestamps where available.
Pending cancellation is false for terminal jobs even when the request timestamp
is retained. Training percentages are exposed only in stages where the source
reports progress, never while queued/uploading. Generation/caption progress,
queue position, ETA and inferred executor failure are not fabricated.

Generation children retain the actual parent batch ID and position. Removing the
parent clears both projected fields. Caption rows retain dataset/image identity;
they are not grouped into an invented historical series. Source detail API links
are returned for every kind, and generation additionally uses its existing
`/generate?job=...` UI link. Training/caption UI deep links are not invented.
Encrypted inputs/results, prompts, owner IDs and executor tokens are not read
into this projection or serialized into the response.

## Consistency and migration

Migration 71 adds per-owner task revisions. Transactional triggers cover source
job writes/deletes, dataset/batch changes, and relevant account access changes.
Owner deletion removes the revision; foreign-owner updates do not change it.
Backfill initializes existing users without rewriting their jobs. Reapplying
migrations does not advance revisions. A rolled-back update also rolls back its
revision. Existing job action endpoints/state machines remain unchanged.

List, count and revision use a read-only repeatable-read transaction. This avoids
combining old rows with a new revision. Pagination sorts by immutable creation
time, source kind and public ID with explicit C collation for deterministic text
ordering. Updates do not move existing rows between pages.

Each page is a new snapshot: newly created work ahead of the cursor appears on a
refresh, not on continuation pages. Deletions/filter changes may change totals
between requests. Cursor bindings include owner, source permissions and normalized
filters. They prevent accidental reuse, not forgery: cursors are not credentials,
and SQL independently enforces scope. Consumers must refresh after a rejected
cursor or changed revision; a cursor does not preserve an old database snapshot.

All stored source rows remain visible until their existing retention worker
removes them. Exposed expiry timestamps are source metadata, not an unproven
claim that a worker has already deleted a result. The feed does not introduce a
new retention policy, workload dispatcher or per-connection polling loop.

## Verification

Final addressed tests passed three times with Go 1.26.6 and an isolated PostgreSQL
16 container. The database used tmpfs, no external network and no published ports;
the runner shared only its test network namespace and mounted source read-only.
The temporary database is removed after the run.

Coverage includes:

- Upgrade from migration 70 with an existing running/encrypted job, backfill and
  migration reapplication without source rewrites.
- All three sources, source details, admin self-scope, owner isolation, revoked
  source permissions, malformed input and absence of private fields in API JSON.
- Kind/state/name/ID/date filters, literal wildcards and SQL-looking search text.
- Same-timestamp ordering across and within sources, continued pagination after
  updates and new inserts, empty results, cursor owner/filter/access mismatches.
- Source percentages, active/terminal cancellation, dataset rename/cascade,
  batch deletion, account access change, owner deletion and transaction rollback.
- 100 concurrent snapshot checks per addressed run (300 in the final repeats):
  the source message records the exact revision produced by its transaction;
  every returned pair must agree, alongside the filtered count.

Final `go test -p 1 -count=1 -timeout=300s ./...` with the isolated PostgreSQL and
`go vet ./...` both passed after the final code changes. Native Windows-only tests
and browser/UI acceptance were not run for this backend-only slice. The final
temporary database was removed successfully; no test session remains running.

## Remaining F07/D06 work

- A real task page, loading/empty/error/offline states and browser acceptance.
- Source-validated actions, including retry/decryption/settlement rules, and real
  training/caption deep-link selection. This read-only slice exposes detail links,
  not a complete action capability model.
- Expandable generation packages and durable caption-series identity/retry rules.
- Source-aware notifications, series-level completion, deduplication and reconnect.
- Verified GPU wait reasons/positions, integration with the later F12 live hub,
  larger-data load/latency checks, full acceptance and agreed deployment.

Production Gateway, ComfyUI, Ollama, OpenWebUI, mining and real GPU work were not
changed or invoked. Outstanding F04 GPU acceptance and F06 baseline approval are
not satisfied by these read-model tests.
