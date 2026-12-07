# Gateway Training Storage Operations - 2026-09-09

Local F11 backend stage. Production, installed agents and user GPU processes
were not changed. The storage workspace and Comfy file lifecycle remain open.

## Operation Lifecycle

Migration 86 adds `training_storage_operations`. A preview stores its creator,
host/credential fingerprint, canonical request hash, exact target IDs/versions,
observed labels/sizes and a 15-minute confirmation deadline. Source paths and
credentials are not stored or accepted from the browser. Source job/profile IDs
remain in the agent preview for the upcoming owner-aware workspace.

The creator must still be an enabled, unexpired administrator when confirming.
Confirmation requires the displayed request hash and an explicit boolean, plus
session CSRF. Duplicate confirmation never sends another delete request. A
cancelled/expired preview cannot become a new operation through replay.

Confirmation changes preview to dispatching under the existing GPU resource row
lock. It refuses known active/uncertain managed work, executor reservations and
older uncoordinated generation/training submissions. A partial unique index
allows one active storage operation per resource. `AcquireGPUWork` and external
executor reservation check this same persistent gate under the same resource
lock. An idle observation cannot override it, and a database connection loss
does not expire or release it. The advisory admission guard is supplementary,
not the durable ownership mechanism.

Only the caller that committed the transition may POST cleanup to the agent.
The local training controller independently excludes execution/submission and
revalidates all targets. Missing source models or unknown source profiles protect
normalized copies: a remaining copy is not advertised as rebuildable without a
known source. Original models and installed LoRA artifacts remain protected.

Host result, confirmed logical bytes, audit event and gate release commit in one
transaction. The host request hash and per-item sizes/file counts must match the
saved preview; oversized, foreign or invalid evidence cannot settle the gate.
Repeated settlement returns the stored outcome without incrementing counters.

## Recovery

A timeout, malformed response or failed result write leaves the operation
dispatching/unconfirmed with zero credited bytes. The worker never retries the
delete POST. It reads the saved host result; missing/expired/interrupted results
use the host fence endpoint to close the exact saved request against late
execution. An unresolved prior result may remain `closed_unconfirmed`, not a
fabricated deletion. Host-local journals and closed IDs prevent a delayed
original request from deleting a newly rebuilt cache after recovery.

Fresh dispatches get a three-minute grace period before automatic recovery;
explicit reconciliation may run sooner. Recovery runs every 30 seconds and
needs no open browser tab or process-local operation map. A changed endpoint or
credential records `host_changed` and keeps the gate. Recovery must use the
original host identity; there is no force-unlock fallback.

## HTTP Contract

- `GET /admin/storage/training`: bounded host inventory (`after`, `limit`).
- `POST /admin/storage/training/preview`: read-only host inspection of `ids`.
- `GET /admin/storage/training/operations`: 50-row history (`offset`), 90-day
  confirmed-byte summary and reporting timestamps; unresolved operations remain
  visible even if older than the reporting window.
- `POST /admin/storage/training/operations`: `{id, ids}` creates the saved review;
  replay of the same ID/selection returns it without re-inspection.
- `GET /admin/storage/training/operations/{id}`: status and retained details.
- `POST .../{id}/confirm`: `{request_hash, confirm:true}`; 202 if unresolved.
- `POST .../{id}/cancel`: `{}` cancels an unsent preview only.
- `POST .../{id}/reconcile`: `{}` reads or closes an existing operation; no delete.

Every route is admin-only and no-store. POST bodies require bounded JSON and
`X-CSRF-Token`; unknown/trailing fields and ambiguous query parameters are
rejected. Internal host errors are translated to stable codes, not local paths.
RESTORE_DRILL_MODE refuses all operation POSTs and internal dispatch/recovery
helpers; read-only inventory reports manual cleanup unavailable. Background
workers remain stopped by the existing restore-drill entry point.

## Retention And Release

Unconfirmed operations retain their complete requests indefinitely. Unsent
previews expire after 15 minutes. A bounded retention worker clears terminal
request/preview/result details and actor-name snapshots after 90 days, preserving
closed operation headers so old IDs cannot be reused. History counts only bytes
confirmed within its displayed window, including an older request settled now.
Account deletion removes the actor FK, not the active operation or gate.

This migration is additive, but older Gateway binaries do not honor the new
admission gate. Do not roll back to one while a storage operation is active or
unconfirmed. Preserve the host journal/closed IDs across agent upgrades and
backups. A new host or reset journal is not evidence that an old request settled.
The subsequent [backup journal stage](TRAINING_STORAGE_BACKUP_2026-09-09.md)
includes the journal and closed IDs in archive v2. The configuration fingerprint identifies an
endpoint/credential pair, not physical continuity of a replaced agent root.

## Verification

The final full Go/PostgreSQL run passed, including common GPU admission and
all Store/Gateway integration tests. Full vet and three native Windows storage
test repetitions passed. Final checks cover restore-drill isolation, worker
recovery before/after host execution, and normalized-copy protection after its
original disappears. Final addressed race checks passed for database, Store,
Gateway, client and training-agent, including admission races and worker restart.
The isolated tmpfs database and its dedicated internal Docker network were
inspected and removed. `git diff --check` passed.

Synthetic tests use a real training-agent HTTP server and temporary model files.
They cover lost response, request not received, interrupted journal, oversized
byte evidence, database/audit failure, changed host identity, late host requests,
CSRF/roles, explicit confirmation, expiry and retention. Store tests include 16
concurrent confirmations, 16 concurrent settlements and 20 direct races between
GPU work admission and storage confirmation. No real GPU execution is started.

## Remaining F11

Comfy host inventory/backlog/protected references, selected inspection/retry and
the storage workspace still need implementation and browser acceptance. Host
journal backup/restore is covered by the linked stage; real host replacement
still requires continuity checks and preservation of newer records. This
training-cache gate does not by itself fence unmanaged ComfyUI uploads or file
use; existing automatic tombstone cleanup is unchanged in this stage.
