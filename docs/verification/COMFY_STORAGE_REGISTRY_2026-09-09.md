# Comfy Storage Registry And Inspection - 2026-09-09

Local F11 read-model and inspection stage. Production, installed Windows agents,
ComfyUI startup and GPU work were not changed. This is not completion of F11/D09.

## Registry

`GET /admin/storage/comfy` reads a repeatable-read, read-only PostgreSQL snapshot.
It lists tracked input reservations/stored files, output cleanup tombstones and
retained output ownership records. It is not a full host filesystem inventory:
unregistered files and physical disk allocation are not inferred from the DB.

Path reuse is explicit: an older tombstone and a newer archived result can both
remain visible when their fingerprints differ. Multiple owners of the same path
are reported as ambiguous, not attributed arbitrarily. A missing ownership row
remains unknown. Unarchived outputs have unknown size/hash, not a fabricated zero
measurement. Reserved inputs may have been transformed or never stored and are
not offered for fingerprint inspection.

Rows expose registry identity/version, expected logical bytes, owner information,
state, hidden-profile origin, eligibility/retry timestamps, attempt count and
last recorded host outcome. Versions bind the row and its observed protection
state, including the fingerprint (which is not separately sent to the browser).
All browser requests use registry keys, never arbitrary paths or host arguments.

Filters: `kind=input|output`; `state=pending|retained|retry|mismatched|unconfirmed|referenced`;
literal filename/subfolder/owner search `q`; `limit=1..100`; `offset=0..100000`.
Unknown/duplicate/malformed parameters are rejected. Default page size is 50.
Ordering uses pending status, eligibility, registration time and unique key.
This is snapshot pagination, not a cursor promising stability across mutations.

Summary totals cover the entire registry, not only the current filter. They count
records and expected bytes, not unique filesystem files. Overdue age is based on
the oldest past eligibility timestamp, not a future retry time. The 90-day receipt
summary combines input and output acknowledgments. Only `deleted` contributes
confirmed bytes; `missing` and legacy aggregate confirmations remain separate.

Known postprocess input references use the same state conditions as existing
automatic cleanup: a blocked upload, active job or ambiguous submission protects
the input. General generation activity, unresolved execution and occupied ComfyUI
executor permits are reported separately and conservatively protect manual work.
This does not decrypt all historical requests to invent precise per-file links.

## Host Inspection

`POST /admin/storage/comfy/inspect` accepts `{items:[{key,version}]}`, at most 50
unique records. It requires admin access, session CSRF, bounded JSON and no query
arguments. A removed or changed selection returns 409 before contacting the host.
The endpoint calls only `/v1/comfy-asset/inspect`; redirects cannot reach deletion.

The host reports matched, missing, mismatched, rejected or I/O-error per exact
file identity. Partial validated observations remain visible, but malformed or
foreign identities are discarded by the existing client contract. Unavailable,
unsupported and unconfigured hosts never fall back to deletion. Internal paths
and raw host errors are not returned. A local receipt timestamp accompanies the
host's observation timestamp; no host observation is implied by a DB-only list.

Inspection changes no cleanup attempts, expiry, quota, receipts or files. It is
also read-only in restore drill. Both endpoints return `no-store` and explicitly
report `manual_cleanup_available=false` with `executor_not_fenced` (or the drill
reason). A successful hash match or an empty queue is not permission to delete.

Host hashing now checks cancellation between reads, compares opened/current file
identity, size and mtime before/after hashing, and checks cancellation before an
unlink. This tightens the existing automatic cleanup implementation but does not
claim an OS-atomic comparison-and-unlink against hostile filesystem writers.

## Schema Corrections

Migration 87 raises the input receipt's tracked size limit to 512 MiB, matching
the input registry since migration 81. The Store validator has the same bound.
Previously an accepted 320-512 MiB postprocess input could be deleted on the host
but rejected by receipt recording, leaving its quota reservation stuck. Existing
receipts and checksums are preserved; older migrations were not rewritten.

Migration 88 indexes output media by filename/subfolder/newest ID. Registry
lookups no longer require scanning all content media for every retained output.

## Verification

- A full `go test -p 1 -count=1 ./...` passed with isolated PostgreSQL, including
  migrations 87/88 and all database, Store and Gateway integration tests.
- The final explicit output predicate and its EXPLAIN plan received a repeated
  addressed race run across database, Store, Gateway, update-agent and client.
  The plan confirms that the real registry query can use the partial path index;
  this is not a claim of measured production latency.
- Full `go vet -p 1 ./...` passed. Additional race tests of the original deletion
  routes and the changed shared fingerprint checker passed.
- Native Windows inspection/deletion tests passed three times. Symlink creation
  was skipped for lack of privilege; a Windows-only junction escape test passed
  three times without changing OS settings. The Linux symlink counterpart passed.
- The temporary tmpfs database, runner and their inspected empty internal network
  were removed. No production container or installed agent was changed.

Tests cover ownership ambiguity, reused paths, missing fingerprints, distinct
retry reasons, the 90-day accounting boundary, reference protection, current and
unknown execution, malformed requests, stale selections and genuine host file
inspection. A 225-record fixture checks all pages without duplicates. Separate
migration/Store tests cover the 512 MiB metadata boundary and replay without
double credit. Cancellation, changed file metadata, redirects, invalid/partial
host evidence and byte-for-byte preservation by read-only inspection are covered.
`git diff --check` passed after the final documentation update. No browser checks
were run because this stage adds no frontend surface.

## Remaining Work

Persistent selected Comfy retry still needs a real host execution/mutation fence
and recovery semantics. No manual delete/retry endpoint was enabled here. Existing
automatic tombstone scheduling is retained; this read model is not a blanket
guarantee that every direct/unmanaged ComfyUI file use is fenced. The storage
workspace, browser acceptance, unmanaged host-file inventory and rollout remain
open. Active-file exclusion must be verified end-to-end before F11 completion.
