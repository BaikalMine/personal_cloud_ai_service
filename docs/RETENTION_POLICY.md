# Data retention policy

The Gateway loads all active data lifetimes into `config.RetentionPolicy`.
Runtime writers pass explicit expiration timestamps to the store; database
defaults are a recovery boundary for manual or older clients, not a second
source of product behavior.

## Managed data

| Data / table | Configuration | Default | Owner and lifecycle |
| --- | --- | ---: | --- |
| Quick-generation history (`quick_generation_variants`) | `GENERATION_RETENTION` | 24 hours | Quick generation. Only terminal attempts expire; queued and running attempts remain. |
| Generated media (`content_media`, `comfy_output_ownership`) | `GENERATION_RETENTION` | 24 hours | Content and file isolation. Encrypted media and orphaned ComfyUI ownership rows expire together. |
| Pinned generated media (`content_media`) | `PINNED_GENERATION_RETENTION` | 30 days | Personal media library. Pinning extends the media, its content event and source job lineage from the time of the action. Unpinning returns the result to the ordinary generation window. |
| AI-content metadata (`content_events`) | `AI_CONTENT_RETENTION` | 7 days | Content review. The event remains after media expiry and renders an archived state instead of a broken preview. |
| ComfyUI inputs (`comfy_input_assets`) | `COMFY_INPUT_RETENTION` | 72 hours | File isolation. User-owned references expire after their last permitted use. |
| Working collection context (`generation_media_collections`) | Owner lifecycle | Until collection/user deletion | Encrypted prompt, settings and input references; at most 40 collections and 128 KiB of source JSON per context. Saving/opening a collection does not renew input or output expiry. |
| Host samples (`host_metrics`) | `HOST_METRIC_RETENTION` | 7 days | Monitoring. The dashboard can display a shorter chart window. |
| Dependency latency (`service_observations`) | `HOST_METRIC_RETENTION` | 7 days | Observability. Stores component/operation outcome, latency and optional generation correlation. |
| Gateway snapshots (`gateway_observations`) | `HOST_METRIC_RETENTION` | 7 days | Observability. Stores queue, backlog, leases, database size and cleanup freshness. |
| Audit (`audit_log`) | `AUDIT_LOG_RETENTION` | 90 days | Operations/security. Export is available before deletion. |
| HTTP telemetry (`proxy_requests`) | `PROXY_REQUEST_RETENTION` | 90 days | Gateway telemetry, including accepted quick-generation requests. |
| Closed WebSockets (`websocket_sessions`) | `WEBSOCKET_SESSION_RETENTION` | 30 days | Gateway telemetry. Open sessions are never removed. |
| Request recovery (`generation_requests`) | `GENERATION_REQUEST_RETENTION` | 7 days | Quick generation. The value cannot be shorter than `GENERATION_RETENTION`. |
| Daily quota counters (`quick_generation_daily_usage`) | `DAILY_USAGE_RETENTION` | 90 days | Generation quotas. Historical dates expire; the current counter remains. |
| Finished invitations (`invites`, `invite_uses`) | `INVITE_HISTORY_RETENTION` | 90 days | Access management. Only expired invitations and their dependent activations are removed. |
| Host output-cleanup receipts (`comfy_output_cleanup_receipts`) | `domain.ComfyCleanupReceiptRetention` | 90 days | Cleanup evidence. Exact deleted, missing and legacy-unclassified outcomes are retained after the pending tombstone closes. |
| Host input-cleanup receipts (`comfy_input_cleanup_receipts`) | `domain.ComfyCleanupReceiptRetention` | 90 days | Cleanup evidence. Reserved and host-observed fingerprints remain distinct; only exact deleted bytes are credited. |

Sessions expire by their own absolute/idle deadlines. Temporary users are
deleted at account expiry, while preserved AI-content and media keep an
explicit deleted-user presentation. Configuration, recipes, proposals,
migration history and other lifecycle-bound tables remain until their owner or
parent object is removed.

Working collections do not pin media. Job bindings (`generation_collection_jobs`)
expire with the job or collection, and result membership expires with the media
or collection. Deleting a collection never deletes or cancels its jobs or files.
Expired input references can remain as unavailable names in its saved context;
owner and expiry checks still apply on every context read and asset request.

`AI_CONTENT_RETENTION` cannot be shorter than `GENERATION_RETENTION`.
`GENERATION_REQUEST_RETENTION` also cannot be shorter than it. The generation
setting deliberately controls both history and binary media so a gallery entry
cannot outlive its usable result. `PINNED_GENERATION_RETENTION` cannot be
shorter than `GENERATION_RETENTION`; a live pin protects the related terminal
variant and durable job from cleanup until the extended media deadline.

## Cleanup execution

Maintenance runs the retention pass at startup and then on the regular
15-minute maintenance interval. Each managed table is deleted independently in
small transactions using `FOR UPDATE SKIP LOCKED`:

- `DATABASE_CLEANUP_BATCH_SIZE` controls rows per batch (default `1000`, range `100..10000`);
- `DATABASE_CLEANUP_MAX_BATCHES` limits batches per table and pass (default `20`, range `1..100`);
- an error in one table is recorded as `partial` and does not skip the others;
- a repeated pass is idempotent and never changes current or active rows.

The administrator page `/admin/storage` reports database/table size, estimated
row count, oldest row, policy owner and the persisted result of the latest
cleanup. Any table unknown to the retention matrix is highlighted instead of
silently growing without an owner.

The AI-content page separately reports live event/media totals and nearest
expiry. `/admin/audit/export` streams the complete audit history up to an
optional RFC3339 `before` boundary as UTF-8 CSV, allowing an administrator to
archive the long-lived log before its retention window closes.

## Physical Output Cleanup

Expiry of an encrypted ComfyUI media row creates or advances its durable output
cleanup tombstone in the same transaction. Candidate media are re-read and locked
before expiry is acted on, so a stale candidate cannot override a changed expiry.
Hiding a result in the personal gallery is distinct from immediate host deletion;
its later cleanup records that lifecycle reason.

The host compares location, size and SHA-256 before deleting a tracked file.
Gateway records `deleted`, `missing` or `legacy_confirmed` in a persistent receipt
atomically with closing the tombstone. Only an exact per-file `deleted` response
credits the matched file length; missing files and aggregate-only legacy replies
credit zero. This is acknowledged logical file length, not a filesystem free-space
measurement. Retrying an already recorded result does not credit it twice.

Failed, rejected, mismatched and unconfirmed requests remain in the tombstone
queue with their original eligibility time, last attempt, reason and next retry.
A partial error response can retain exact successful per-file acknowledgments
while leaving the other files pending. Lost host acknowledgments can undercount
deleted bytes, but are never replaced with an inferred deletion.

The new `/v1/comfy-asset/inspect` update-agent endpoint is read-only and separate
from deletion. Its matched bytes are only a dry-run observation. The client does
not follow redirects or fall back to the delete endpoint. These receipts alone
do not imply active-file exclusion. The separate opt-in Gateway/host operation
protocol is described below; the storage workspace remains a later F11 stage.

## Physical Input Cleanup

Input expiry keeps the existing postprocess active/unconfirmed-job exclusions.
Each successful host result is now committed to `comfy_input_cleanup_receipts`
atomically with releasing the tracked input and its quota. Last outcomes and
attempt times remain on deferred input rows; their original expiry is unchanged.
Finalizing an upload resets the retry observation for its new stored lifecycle.

The receipt retains the reserved identity separately from the fingerprint sent
to the agent: ComfyUI may transform an image before storing it, so a reserved
input's observed length can differ from its quota reservation. A stored input
must retain its exact tracked fingerprint. Only the matched `deleted` identity
contributes bytes; missing, legacy aggregates and lost responses do not. Exact
partial-error acknowledgments are retained, while conflicting per-file replies
and invalid aggregate counts leave quota and cleanup intent pending.

These receipts are not an execution fence. Selected operations below require
the distinct guarded host protocol. The legacy automatic path retains its prior
boundary for unmanaged work and path reuse. A failed/stale receipt never permits
a second automatic host call in the same worker pass.

## Queued Generation Inputs

Migration 89 records verified input manifests alongside prepared generation
payloads. An active job protects each bound input even after its storage TTL.
New jobs cannot adopt expired inputs. Unknown legacy manifests conservatively
protect all tracked inputs until execution is resolved; absence of new rows is
not evidence that an encrypted historical job has no inputs. Terminal UI state
does not override an accepted/unconfirmed executor lacking resource release.

Reference rows follow generation-job retention, which already requires confirmed
resource release. They are not a second copy of media and do not add freed bytes.
Input expiry selection shares a transaction publication barrier with manifest
updates. This is not host-side upload/execution fencing. The opt-in selected
operation protocol below adds that separate boundary and remains off by default.

## Gateway ComfyUI Storage Operations

Migration 90 retains the exact selected registry versions, host file identities,
creator and both host journal identities in `comfy_storage_operations`. Explicit
confirmation revalidates the selection and claims the common GPU admission gate.
Only one caller may send deletion; all recovery reads or fences its original ID.
The claim has no timeout release and survives actor deletion. Old automatic
candidate/receipt paths cannot settle a currently claimed registry entry.

Both executor fencing and guard-window closure are required before final host
outcomes, input quota, registry receipts, operation totals and admission release
commit in the same transaction. Partial results retain failed items. Expired
host detail is not deletion proof and does not free an unknown input reservation.
Only acknowledged `deleted` file lengths count as freed bytes.

Previews expire after 15 minutes. A bounded worker prunes terminal details after
90 days but keeps closed IDs/request hashes indefinitely. Active/unconfirmed
operations are not pruned. `COMFY_STORAGE_CLEANUP_ENABLED` defaults to false;
when enabled, it disables the legacy automatic host-delete path and runs the
guarded retention lifecycle below. Coordinated backup of both Comfy journals
remains required before rollout.
See [operation evidence](verification/COMFY_STORAGE_OPERATIONS_2026-09-09.md).

## Guarded Automatic ComfyUI Retention

Migration 91 distinguishes `manual` operations from system `retention` operations.
Existing records remain manual, including records whose creator was deleted.
Retention has no administrator actor and cannot adopt or confirm a manual preview.
The selected versions, operation journal and execution claim commit atomically;
an unsuccessful or ambiguous commit never grants permission to send deletion.

One worker runs every 15 minutes, selecting at most 50 due records across input
and output storage. It uses stored fingerprints and existing output tombstones,
not arbitrary host paths. It respects retry timestamps, the original retention
deadline, live input references, unknown legacy input manifests, ambiguous input
paths and retained output media. Unconfirmed upload reservations and unknown
fingerprints are excluded before applying the batch limit.

Ready GPU work has priority over maintenance. Busy/unconfirmed work, executor
permits and other storage operations still prevent dispatch through the same
admission checks used by manual cleanup. Host failures have bounded worker backoff;
per-file failed outcomes retain the existing six-hour retry delay. An unresolved
claim blocks later batches until its original ID is read or fenced. Recovery
continues if new cleanup is disabled, but restore drill mode sends no requests.

Only the successful claim caller sends Execute, exactly once. Reconciliation,
receipt accounting, quota release and detail retention use the manual operation
implementation. A missing file contributes zero bytes; an unconfirmed file keeps
its reservation. See [retention evidence](verification/COMFY_STORAGE_RETENTION_2026-09-09.md).

## ComfyUI Journal Backup

ComfyUI executor/guard journals now have a separate paired ZIP in backup-set v3.
Export preserves all closed IDs, including expired compact receipts, and does not
prune pending intents, held windows or undelivered GPU receipts. Restore only
publishes a new isolated directory, with unchanged host bindings and persistent
execution-block markers. It does not authorize retention or clear Gateway claims.
The drill refuses a database containing ComfyUI storage operations when this
archive is missing. See the [restore runbook](RESTORE_RUNBOOK.md#журналы-очистки-comfyui).

## Training Host Cleanup Journals

Manual training-cache operations keep a host-local journal under the training
root's `.storage-cleanup` directory. A durable intent precedes unlinking; a
partially persisted or interrupted operation is not re-executed on replay.
Terminal result details are retained for 90 days. Pruning first persists a
compact closed operation ID and request hash, retained indefinitely to prevent
late requests from deleting a rebuilt cache. Running/unconfirmed journals are
not pruned automatically. Fence recovery can close an interrupted operation
without upgrading its unknown outcomes to success.

Reported bytes are logical lengths of files whose unlink was acknowledged,
not measured free space. A missing file contributes zero. Original models,
installed trained artifacts and unmanaged paths are outside cache cleanup.
The separate Gateway operation lifecycle requires a saved preview and explicit
confirmation; it does not replace the installed artifact lifecycle.

## Gateway Training Storage Operations

`training_storage_operations` keeps the creator, exact host/request binding,
preview and result. Unsent previews expire after 15 minutes. Active/unconfirmed
requests are not expired or pruned: they hold the admission gate until the
original host confirms a terminal result or closes the request against late
execution. Read-only status or an idle queue never releases that gate.

A bounded worker clears terminal request/preview/result JSON and creator-name
snapshots after 90 days. Compact closed headers remain, preventing ID reuse.
The displayed summary counts acknowledgments within 90 days, not the request's
creation date. Clearing journal details or hiding a UI item is not physical
file deletion and does not add freed bytes.

## Generation Submission Receipts

`generation_submissions` retains a compact account/kind/request binding for
ordinary submissions and batches, independently of job and batch history.
An absent request can be closed against late creation only in a transaction
serialized with the original claim. A read returning no row is not proof that
the original POST was never received. Closing a bound request does not cancel
the executor; existing job/batch cancellation must confirm its outcome.

Receipt rows contain identifiers, a closure flag and creation time, not prompts,
parameters or media. They are not automatically pruned. Deleting generation
history keeps the binding and makes that request ID permanently unavailable for
replay; deleting the account cascades its receipt rows. Migration 92 backfills
existing owned job and batch bindings. Legacy unbound generation requests are
not declared cancelled merely because their prompt ID is missing.

Browser recovery stores account-scoped per-request pointers, not form data.
Pending pointers have no age-based expiry. Cancellation and terminal markers
are independent monotonic writes so another open tab cannot silently clear them.
Confirmed completion removes the detailed local pointer and leaves a compact
terminal marker; clearing site storage removes these browser-only recovery
pointers, not the server jobs or their durable receipt bindings.
