# Comfy Storage Exclusion - Implementation Design

Update: [Gateway selected operations](COMFY_STORAGE_OPERATIONS_2026-09-09.md)
now connect the saved selection, common admission, single dispatch, read/fence
recovery and transactional settlement as an off-by-default mode. Coordinated
backup of both journals, guarded automatic cleanup and the storage UI remain
open. The design rationale below records the preceding boundaries and is not a
claim that the whole F11 protocol has been rolled out.

F11 implementation in progress. This document defines the next required boundary;
it is not evidence that the boundary exists. No production/agent/ComfyUI rollout
is authorized by this design. The preceding verified stage is
[registry and inspection](COMFY_STORAGE_REGISTRY_2026-09-09.md).

Update: the [opt-in guard participant](COMFY_STORAGE_GUARD_2026-09-09.md) is now
implemented and tested in isolation. The complete protocol remains open;
queued-reference implementation is updated below. No selected deletion is enabled.

The [host executor](COMFY_STORAGE_EXECUTOR_2026-09-09.md) now journals execution,
obtains/closes that guard window and fences replays. Gateway operation settlement
and coordinated backup/restore remain to be added. Input-reference admission is
implemented in the linked update below.

## Existing Boundaries

`integrations/comfyui_gpu_guard/guard.py` serializes `/prompt` and `/api/prompt`
with `Guard.admission`, acquires durable Gateway executor permits, and wraps
queue/executor entry points. It checks hook health and retains terminal GPU
receipts in SQLite. Its status includes a process instance ID. Its new opt-in
storage participant also tracks mutating HTTP handlers and persists maintenance
windows/closed IDs in SQLite. That participant is not installed or connected to
the Gateway/update-agent operation lifecycle yet.

The Windows update-agent has an optional private storage configuration, a rooted
execution journal and guard-window client. Its new operation routes are separate
from the legacy automatic-delete calls. Enabling the new host mode rejects those
legacy calls; Gateway automatic-cleanup transition and rollout are still needed.

The Gateway registry currently always reports manual cleanup unavailable.
Training-cache operations already hold a durable GPU admission gate, but their
protocol cannot be treated as proof of ComfyUI file exclusion.

## Required Protocol

- Save the exact registry selection, fingerprint and creator before confirmation.
  Only expired tracked inputs and existing output tombstones are retry targets;
  retained originals/results and arbitrary browser paths are not accepted.
- Confirmation revalidates references and claims the common resource atomically
  with other admission paths. A database connection loss must not release it.
- A healthy Comfy guard must grant an exclusive storage window after relevant
  active execution and accepted writes have quiesced. Empty-queue polling alone
  is insufficient. Prompt admission, queue/executor hooks and file mutations
  must honor the same window; direct/unmanaged access needs an explicit boundary.
- Persist the window and closed operation IDs so normal guard restarts cannot
  reopen admission while an update-agent deletion may still be executing.
- Bind the window to operation ID, request hash and executor identity. A delayed
  hold/release for a closed ID cannot interfere with another operation.
- The file executor must journal intent before unlink, revalidate every target,
  save per-file evidence and never replay deletion from an interrupted journal.
  Retrying a request after a lost response reads or fences its original ID.
- Release the host window only after the file executor has proved that the old
  operation cannot unlink again. A timeout, missing response, stale idle snapshot
  or expired lease is not that proof. No force-unlock fallback is part of F11.
- Final host evidence, registry receipt/quota settlement and Gateway admission
  release must preserve uncertainty and avoid double counting. Host identity or
  journal continuity loss remains unresolved rather than guessed successful.
- Preserve host operation journals in backup/restore and upgrades. An old backup
  cannot overwrite newer closed IDs or establish the outcome of later operations.

The likely implementation is a durable guard maintenance window with rooted
file execution in the Windows agent. Its exact endpoint/configuration contract
must be verified against current guard/controller code before implementation.

## Queued References

Update: [ordinary generation input manifests](GENERATION_INPUT_REFERENCES_2026-09-09.md)
now bind single jobs, batches, verification batches and repeats transactionally.
Expiry selection and registry views honor these bindings and conservatively
protect unknown legacy manifests. This addresses the admission-reference gap
described below, not the remaining durable host-operation lifecycle. The
following paragraphs retain the original design rationale.

Normal generation `validateGenerationAsset` currently checks the user's namespace,
not the database expiry of a tracked input. Merely excluding GPU execution during
deletion would still allow a newly queued job to claim a soon-deleted filename.

Before enabling selected retry, add admission/reference semantics for all normal
generation/batch/repeat paths, not only postprocess inputs. Existing
`generation_postprocess_inputs` already protects blocked uploads, active jobs and
ambiguous submissions. New tracked references need atomic validation/locking with
cleanup selection; encrypted historical requests require conservative protection
until their resource use is known. Do not infer that absence of a new reference
row proves an old job uses no inputs.

## Acceptance

Use temporary roots, a real isolated PostgreSQL and synthetic guard/agent servers.
Verify active/queued jobs, uploads, external guarded prompts, restart, late hold,
late delete, changed fingerprint, partial deletion, result-write failure, lost
response, fence/release ordering, interrupted/expired journals and concurrent
admission. Check Windows junctions and normal file handles natively. Never start
real GPU work or alter the installed ComfyUI startup to test this implementation.

Existing tombstones and retry/accounting contracts must be retained. The final
automatic-cleanup behavior with a missing/older guard must be explicit and part
of compatibility/rollout acceptance; a silent unsafe fallback cannot support an
active-file exclusion claim. The storage workspace, unregistered host inventory,
browser acceptance and full F11/D09 completion remain required after this layer.
