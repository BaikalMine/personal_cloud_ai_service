# Generation Input References - 2026-09-09

F11 local implementation stage. No production, installed-agent, ComfyUI startup,
GPU or mining changes. This is not authorization to enable manual deletion.

## Implemented Contract

Migration 89 adds an explicit verified-manifest marker to generation jobs and
`generation_input_references`. Historical encrypted payloads remain unknown;
neither input_count=0 nor an absent reference row invents a verified manifest.
Reference rows follow job retention by cascade. They do not cascade from input
records, so an acknowledged physical cleanup does not rewrite a retained job's
historical input identity. Existing job retention already requires terminal
state and confirmed resource release.

Gateway derives the manifest from the prepared form's image slots, audio and
video. Single-job preparation, batch children, LoRA verification batches and
confirmed repeats bind those paths in the same transaction as their payload.
Stored ownership, a unique tracked path and unexpired storage are required for
new references. Reserved uploads, missing/foreign paths, ambiguous path records,
malformed names and expired inputs are rejected. Duplicate use of the same
input has one durable reference. This does not imply byte-level attestation of
the actual files loaded by ComfyUI.

A previously bound job may re-prepare its same input after TTL while waiting;
another job cannot newly adopt that expired file. Replaying an accepted batch
or repeat reads its existing receipt without validating it as a new admission.
A failed child rolls back the whole batch, references, request identities and
quota changes. HTTP admissions return a 409 with a re-upload message; failure
handling retains the original job identity so a rejected single job can close.

Input cleanup selection and manifest publication share a transaction advisory
lock. The scan takes a fresh READ COMMITTED snapshot after that lock is held;
asset row locks serialize binding against finalization and receipt settlement.
The lock is a database publication barrier, not a durable host execution gate.
Migration 89 also invalidates the verified marker and takes the same barrier
when any caller changes payload_cipher, including callers unaware of the new
column. Nil manifests stay unknown; a non-nil empty manifest is input-free.

Automatic expiry selection and the administrative registry now protect bound
inputs of nonterminal jobs. A terminal UI state alone does not release them:
accepted or ambiguously submitted work needs rejection or resource-release
evidence. Uninventoried live/uncertain jobs conservatively protect all tracked
inputs. The registry distinguishes this condition with unknown_input_manifest
and generation_inputs_unknown; it does not call every ordinary reference a
postprocess reference. Existing postprocess-specific protection remains intact.

## Verification

- Addressed PostgreSQL tests passed for migration defaults, legacy field
  preservation, stale-manifest invalidation, cascade retention, ownership,
  reserved/expired/ambiguous inputs, resumed bindings and terminal uncertainty.
- Batch and repeat transaction tests passed: failure leaves no partial rows or
  quota usage; accepted replays do not create another operation after TTL.
- The concurrency test pauses a real transaction after binding, expires its
  file and verifies that cleanup waits for commit and excludes that live input.
- Four HTTP scenarios passed: single/batch, current/expired input. The failed
  single job retains its identity, closes and leaves quota unused. No prompt
  is sent in any admission test.
- Full final `go test -p 1 -count=1 -timeout=240s ./...` passed with isolated
  PostgreSQL and the combined FFmpeg/Python image: database 29.333s, Gateway
  97.086s, Store 32.562s, all remaining packages passed. No runtime edits followed.
- Addressed `-race` verification passed: database 6.485s, Store 4.508s, Gateway
  3.469s. Full `go vet -p 1 ./...` and `git diff --check` passed.

The first full run exposed two legacy migration snapshots that included the
new column and an inventory expectation that did not account for unknown live
jobs. The snapshots now compare every old field and the new migration has its
own false-by-default assertion. No historical payload data was rewritten.

The isolated PostgreSQL container used tmpfs, no published ports and network
mode none. All database test runners finished; that exact temporary container
was removed. Shared compiler/module caches and existing preview services remain.

## Remaining F11 Boundaries

This layer does not fence host uploads, external prompts, unmanaged writers or
output deletion. Manual ComfyUI cleanup remains unavailable. The Gateway still
needs durable selected operations, atomic shared-resource admission, actual
guard/executor coordination and read/fence-only recovery after uncertain sends.
Legacy automatic host deletion still needs the coordinated transition described
in COMFY_STORAGE_FENCE_DESIGN_2026-09-09.md; there is no unsafe fallback claim.

Both host cleanup journals need coordinated backup/restore. The storage UI,
unregistered host-file inventory, installed-core acceptance, rollout and the
full F11/D09 and broader product/redesign goal remain open. Postprocess uploads
retain their existing separate reference protocol; active uninventoried jobs
can conservatively delay cleanup until their execution is resolved.
