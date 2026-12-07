# Training Storage Protocol - 2026-09-09

F11 local implementation stage, not a completed storage workspace or rollout.
Production, installed agents, ComfyUI, mining and GPU execution were not changed.

## Implemented

The training-agent catalog distinguishes original model references, normalized
model copies (including partial files), job dataset archives/extracted files,
training caches, temporary output, installed trained artifacts and unmanaged
model-directory entries. Target IDs are derived by the agent; callers cannot
provide filesystem paths. Job/profile/Gateway IDs remain attached to entries.
Original models, installed artifacts and unmanaged paths cannot be selected for
cleanup. An uninspectable original model identity fails the catalog closed.

`GET /v1/storage` returns bounded cursor pages; `POST /v1/storage/preview` scans
an explicit selection without writes. Each page has a checked time and a
completeness flag for that page, not the entire host. Missing and uninspectable
items are distinct. Byte counts are regular-file logical lengths.

`POST /v1/storage/cleanup` binds an operation ID to a canonical selection and
its metadata/membership versions. The controller's storage RW lock excludes
submission, execution and job deletion during cleanup. Active, queued and
execution-unconfirmed jobs protect rebuildable data. All selections are checked
again before the first unlink; one invalid entry rejects the entire plan.

Traversal uses rooted handles, refuses symbolic links/junctions, bounds entry
counts and checks cancellation. Cleanup removes inspected entries individually,
never calls recursive deletion on a caller-provided path, rechecks identity,
and leaves new/changed entries in place. The directory metadata fingerprint
excludes directory size/mtime because Windows can refresh them merely by reading.
File size/mtime and directory membership remain bound to the preview version.

The host writes a synced intent before deletion, then per-target results and a
final result. Replays read the existing result without executing deletion again,
including when a new cache now occupies the old path. Reusing an operation ID
for another selection is rejected. Readback of a journal interrupted by restart
is unconfirmed; missing files and unknown outcomes never invent freed bytes.

`GET /v1/storage/operations/{id}` only reads a result. The separate fence endpoint
closes a never-started or interrupted operation against late execution, after
local exclusion. It does not claim that an unknown prior deletion was successful.
Completed details are retained 90 days; a compact closed ID/hash remains so
retention cannot reopen an operation. Unconfirmed journals are not auto-pruned.

## Gateway Boundary

`GET /admin/storage/training` exposes the validated host inventory to admins.
`POST /admin/storage/training/preview` requires admin access and session CSRF,
bounded JSON and a valid explicit selection. The subsequent
[Gateway operation lifecycle](TRAINING_STORAGE_OPERATIONS_2026-09-09.md) now
provides saved review, explicit confirmation and recovery through separate
routes. Observation routes remain read-only. Host errors do not expose local
paths; old endpoints, invalid responses and unavailable agents remain failures.
No redirect or fallback can switch an observation to the host delete endpoint.

## Verification

- All Go packages passed without `TEST_DATABASE_URL`; PostgreSQL-dependent tests
  were skipped in this stage. No schema or Store changes were made here.
- Full `go vet -p 1 ./...` passed. Addressed race tests cover the storage protocol,
  training-agent and Gateway observation boundary.
- Cross-compiled Windows tests ran natively with `-test.run=^TestTrainingStorage`
  and `-test.count=3`. Junction tests and read-only fingerprint stability passed.
- Synthetic-file tests cover protected sources/artifacts, every active state,
  unconfirmed work, read-only previews, selection changes, partial removal,
  journal write failure, retained/expired results, replay and late-request fencing.
- HTTP tests cover host authentication, malformed/oversized/trailing requests,
  pagination bounds, admin/CSRF checks, unsupported agents, redirects and no
  destructive administrative route. No browser baselines or UI were changed.

## Still Required

Persisted Gateway operations, creator binding, admission coordination and
recovery are now covered by the linked operation stage. Comfy protected-reference
inventory and selected retry, storage workspace UI and browser acceptance remain
open. This host-local lock
does not fence unmanaged OS processes or ComfyUI use of trained artifacts.
Versions are metadata/membership fingerprints, not content hashes, and rooted
traversal is not a guarantee against a hostile process with host filesystem write
access. New manual Gateway deletion must not infer safety from an idle snapshot.
Existing automatic training cleanup and artifact lifecycle were not redesigned.
