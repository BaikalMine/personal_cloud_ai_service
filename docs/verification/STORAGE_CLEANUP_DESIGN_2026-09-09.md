# Storage And Cleanup Design - 2026-09-09

F11/D09 work in progress. No production or agent rollout is authorized by this
implementation work; tests use synthetic files and an isolated database.

## Required End State

The storage workspace must separate database bytes, tracked host files, original
models, trained artifacts, rebuildable training caches and normalized model
copies. It must show pending physical deletion, backlog age, retry/mismatch
reasons, host freshness and actual confirmed freed bytes. Manual cleanup needs a
read-only preview of exact targets, explicit selection/confirmation, revalidation
and a safe retry. Active or execution-unconfirmed files must be protected.

## Current Evidence

Output tombstones survive media expiry and match host files by name, location,
size and SHA-256. However, successful tombstones are deleted without a receipt;
only attempt counts and next retry times remain for failures. Gateway logs have
aggregate counts, not a durable byte-accounting source. Input reservations have
their own quota and cleanup lifecycle, including postprocess protections.

Removing media from the personal gallery currently hides it; it does not request
immediate physical erasure. Retention separately archives/removes database media
and eventually requests host deletion. This distinction must remain explicit.
The output archive may be kept in PostgreSQL after the duplicate ComfyUI file is
cleaned. Pinning the library copy does not itself prove use of the host copy.

Training owns its job directories and normalized copies under its private root.
Original model paths are configuration references, never cleanup candidates.
Its current cleanup ignores some filesystem errors and lacks inventory/receipts.
Deleting a completed LoRA can also affect later generation users: training state
alone is not a sufficient in-use check for installed artifacts.

## Execution Order

1. Persist output cleanup receipts and bounded retry reasons in the existing
   tombstone lifecycle. Close a tombstone only in the same transaction as its
   receipt. Count bytes only for an exact per-file `deleted` acknowledgment;
   `missing` contributes zero. Legacy aggregate-only completion remains explicitly
   unclassified and contributes zero bytes. Validate duplicate/conflicting replies.
2. Add a separate read-only host inspection endpoint using the same path and
   fingerprint validation. It must never create, rename or delete files. A preview
   is an observation, not permission to delete later without revalidation.
3. Extend persistent observations to input cleanup, protected references and
   retry selection. Add bounded listing/filtering and transactional claim/review
   checks for manual operations; do not accept arbitrary host paths from the UI.
4. Add training-host inventory and selected cache cleanup with local controller
   exclusion, durable receipts and protection for active/unconfirmed work. Keep
   original models read-only; trained artifacts use their owner-aware lifecycle.
5. Connect the storage workspace and prove database, unavailable host, mismatch,
   absent file, active work, lost response, retry and browser interaction cases.

## Safety And Accounting

An empty ComfyUI queue is only a snapshot, not a deletion fence. Do not claim full
active-file safety from queue polling alone. The existing opt-in GPU guard and
training controller provide admission boundaries that must be evaluated before
enabling new manual cleanup. External/unmanaged execution cannot silently be
declared safe. Until a host can prove exclusion, a manual operation must remain
blocked with a clear reason. No force-delete/force-unlock bypass is part of F11.

Receipt history is retained for 90 days and the UI must label the reporting
window. It is logical file length acknowledged as removed by the host, not a
measurement of filesystem allocation, compression, hard links or reclaimed
PostgreSQL pages. A lost deletion response followed by `missing` may undercount;
it must never invent freed bytes. Separate host receipts will be needed for
exact retry recovery when expanding the agent protocol.

Output receipts/read-only inspection and input receipts are now implemented as
separate local stages. This does not complete F11: protected-reference inventory,
manual-operation exclusion, training inventory and the workspace remain required.

Training-host inventory, local controller exclusion and replay-safe cache cleanup
are now implemented in [the training protocol](TRAINING_STORAGE_2026-09-09.md).
Gateway's [durable manual operations](TRAINING_STORAGE_OPERATIONS_2026-09-09.md)
now coordinate training-cache confirmation and recovery with shared admission.
Comfy protected-reference views/selected retry and the storage workspace remain
required before F11 can be accepted.

[Tracked Comfy records and read-only inspection](COMFY_STORAGE_REGISTRY_2026-09-09.md)
now expose backlog, ownership ambiguity, expected bytes, confirmed receipt totals
and known protection reasons. They do not enable manual retry; host exclusion,
full active-file safety and the workspace are still required.
