# Gateway ComfyUI Storage Operations

F11 implementation stage, 2026-09-09. This is repository implementation and
isolated acceptance, not a production rollout or completion of F11/D09.

Subsequent stage: [guarded automatic retention](COMFY_STORAGE_RETENTION_2026-09-09.md)
now uses this operation lifecycle. Statements about automatic dispatch below
describe the boundary at the end of the earlier manual-operation stage.

## Saved Selection And Admission

Migration 90 adds `comfy_storage_operations`. A preview retains its creator,
configured endpoint/credential fingerprint, exact request hash, host executor
identity, Comfy guard journal identity and ordered registry selection. Only
expired stored inputs and existing eligible output tombstones are accepted.
Retained result records, unresolved uploads, protected input references,
ambiguous case-insensitive input paths and paths with retained output media are
rejected. Filename, subfolder, storage type, size and SHA-256 come from the
registry, never arbitrary browser paths.

Registry keys (`input:<reservation>` and `cleanup:<id>`) map explicitly to
operation-local host ordinals (`input:<n>` / `output:<n>`). The host protocol and
its existing journals remain version 1. Canonical readback validates the mapping
against the saved request before it can be dispatched or settled.

Confirmation locks the common GPU resource and revalidates the creator, preview
age, host identity and selected registry versions. It shares the input-manifest
publication barrier. Held/uncertain GPU work, reserved/running executor permits,
unreleased generation submissions and submitted active training block the claim.
Comfy storage and training storage operations exclude each other under the same
resource row lock. A committed `dispatching` or `unconfirmed` operation also
blocks managed work, external GPU permits and mining resume checks through the
existing shared admission predicate.

Only the caller that commits `preview -> dispatching` may call `Execute` once.
Connection loss, HTTP timeout, expiry of a preview timestamp and actor deletion
do not release this claim. New input references cannot adopt a claimed input;
input-free jobs may still wait in the queue. The legacy candidate readers omit
claimed registry IDs, and legacy receipt writers cannot settle an active
selection. These database protections do not substitute for the host guard.

## Recovery And Accounting

Recovery first checks the configured host and both persistent identities. It
then uses `Read`, or `Fence` for a missing/unconfirmed request or an incompletely
closed guard window. It never calls `Execute`. Closing an ID that never arrived
produces the agent's `rejected` receipt and prevents a delayed original execution.
A restarted executor reads the same journal. A changed endpoint, credential,
executor root identity or guard journal leaves the operation unresolved.

Settlement requires both `executor_fenced` and `guard_closed`, not merely a
terminal file status. It inserts exact input/output receipts, releases input
quota, records per-file retry observations, writes operation totals and audit,
invalidates the old GPU observation and releases admission in one transaction.
A persistence failure rolls everything back and retains the durable claim.
Concurrent readback/settlement cannot count the bytes twice.

Only exact `deleted` outcomes contribute logical file lengths. Missing files
contribute zero; changed/rejected/unconfirmed items remain pending. An expired
compact host receipt can prove fencing but supplies no per-file deletion proof:
it closes the operation as `closed_unconfirmed` without freeing quota or
inventing bytes. This is not a measurement of physical free disk space.

Unconfirmed operations are never pruned. Previews expire after 15 minutes;
terminal request, selection, result and creator-name details expire after
90 days. Closed IDs and request hashes remain to reject delayed ID reuse.

## Administrative API

- `GET /admin/storage/comfy/operations` lists recent history, active operations
  and confirmed byte totals, with bounded offset pagination.
- `POST /admin/storage/comfy/operations` saves the exact `{id, items}` selection.
- `GET /admin/storage/comfy/operations/{id}` reads one saved operation and files.
- `POST .../{id}/confirm` requires `{confirm: true, request_hash}` from its
  still-active administrator creator.
- `POST .../{id}/cancel` cancels only an unclaimed preview.
- `POST .../{id}/reconcile` reads/fences an active operation; another current
  administrator can recover it after the original actor is gone.

All mutations require the existing authenticated admin boundary and CSRF token.
JSON bodies, paths, hashes, keys and query strings are bounded and validated.
No force-delete or force-unlock route exists. Restore drill mode refuses all
these mutations and makes the recovery worker perform no host requests.

`COMFY_STORAGE_CLEANUP_ENABLED=false` is the default. Enabling it requires
`COMFY_GPU_GUARD_REQUIRED` and a configured update agent; each new operation also
requires the live opt-in storage protocol. Disabling new operations does not
abandon recovery of an existing claim. The administrative registry reports
availability separately from permission to actually execute a selection.

The new mode disables legacy automatic host deletion. Expired database outputs
can still become tombstones; input reservations and pending tombstones remain
until a guarded selected operation settles them. Guarded automatic dispatch is
not implemented in this stage. With the new mode off, the existing legacy
behavior is unchanged; no new active-file exclusion guarantee is claimed for it.

## Verification

Addressed tests passed against a dedicated PostgreSQL with no published ports:
config, migration, Store, Gateway and update client. Coverage includes 16-way
duplicate confirmation and settlement, receipt/audit failure rollback, exact
mapping, partial/expired evidence, concurrent training admission, a paused SQL
input-manifest publication, changed versions, retained/ambiguous files,
ownership revocation, deleted actors, retention and ID replay.

HTTP tests run the real update-agent executor and journal against temporary
files, with a synthetic guard protocol server. They cover successful deletion,
response loss before/after execution, host restart, guard-close failure, database
write failure, changed guard identity, disabled-new-operation recovery, delayed
original execution after fencing, CSRF/role/body/path validation, restore drill,
and refusal to use legacy automatic deletion in the new mode.

Final checks passed without runtime edits between them:

- Full `go test -p 1 -count 1 -timeout 240s ./...` with the isolated PostgreSQL
  and `COMFY_GUARD_TEST_PYTHON=python3`: all packages passed (database 30.661 s,
  Gateway 99.198 s, Store 37.151 s). FFmpeg was present in the test image.
- Addressed `-race` checks for the migration, operations, training exclusion,
  input references, HTTP recovery and update client: database 6.421 s,
  Store 10.103 s, Gateway 7.564 s, updates 1.081 s, all passed.
- Full `go vet ./...` and Windows amd64 `CGO_ENABLED=0 go build ./...` passed.
  Cross-built Windows programs were not installed or executed.
- `git diff --check` passed. The disposable PostgreSQL was verified as network
  `none`, no published ports, tmpfs-only data and no persistent mounts, then
  removed. Shared build/module caches and earlier preview services were retained.

No browser layout, JavaScript or screenshot baseline was changed by this stage.
No installed agent, user ComfyUI process, GPU workload, mining process or
production database was changed. The earlier real Python guard and native
Windows host evidence remains in the executor report; the HTTP fixture above
does not claim to reproduce a running ComfyUI installation.

## Remaining F11 Work

Coordinate backup/restore of both Comfy storage journals, transition automatic
cleanup to this guarded lifecycle, add unregistered host inventory and implement
the storage workspace with browser acceptance. Installed-core and deployment
acceptance remain separate. Arbitrary filesystem access outside the guarded
ComfyUI request/process boundary is not turned into a supported cleanup target.

Related evidence: [input references](GENERATION_INPUT_REFERENCES_2026-09-09.md),
[host executor](COMFY_STORAGE_EXECUTOR_2026-09-09.md),
[guard](COMFY_STORAGE_GUARD_2026-09-09.md), and
[design](COMFY_STORAGE_FENCE_DESIGN_2026-09-09.md).
