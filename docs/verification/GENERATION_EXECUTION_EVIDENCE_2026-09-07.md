# F09 Submission Evidence

Date: 2026-09-07. Status: implemented and verified locally.
Scope is the submission-evidence part of F09, not all reproducibility or
postprocessing. Full requirements remain in
`GENERATION_REPRODUCIBILITY_DESIGN_2026-09-07.md`.

## Implemented

Migration 76 adds `generation_job_executions`, a separate encrypted record per
generation job. The existing form payload and content/variant projections are
not relabelled as execution evidence. The record is inserted atomically with
the guarded pre-network submission marker. A conflicting insert rolls back the
marker; a stale worker cannot write evidence or send. There is no update/upsert
path that can replace evidence after the first send attempt.

The common dispatcher used by ordinary, batch and LoRA-check generation captures
the snapshot inside `submitComfyPrompt`'s callback, after unique output prefixes
have been attached. It records:

- manifest content/version/digest when a matching family manifest exists;
- workflow definition and digest, plus exact submitted graph and digest;
- resolved server input and a decimal-string seed without JavaScript rounding;
- the object-info catalog fingerprint, source and observation time;
- referenced loader files, including active rgthree/CR LoRA stacks, RIFE and
  upscale model categories, without inventing file hashes;
- input slots, roles and source metadata, including sparse image slots;
- parent job public ID that remains recorded after the parent row is deleted.

Assistant proposal/original drafts are excluded from resolved execution input;
they have their own audit. The snapshot's graph and selected prompt still retain
the actual submitted text. All this private material is encrypted at rest.

`GET /generate/jobs/passport?job=ID` is owner-scoped, including for administrators,
and checks current type access. It returns `private, no-store`, rejects invalid
or duplicate IDs, and gives indistinguishable foreign/missing responses. A
recorded send attempt is not automatically described as confirmed execution:
confirmation and explicit rejection are separate from the saved snapshot.

Jobs without evidence return `not_recorded`; no migration backfill invents old
graphs. Recovery of content projections uses saved resolved input/definition
when available rather than parsing old values with today's workflow defaults.
Legacy jobs keep the old recovery path but it never becomes historical evidence.
Deleting a generation job also deletes its execution record by FK cascade.

## Verification

Final-source checks:

- Full uncached Go suite with isolated PostgreSQL passed:
  `go test -p 1 -count=1 ./...`.
- Final `go vet ./...` passed.
- `git diff --check` passed.
- Targeted PostgreSQL race-detector run passed:
  `go test -race ./internal/gateway -run 'GenerationExecution|GenerationPassport|GenerationDispatch' -count=1`.

Automated evidence lives in:

- `internal/database/generation_execution_migration_test.go`: migration from 75
  preserves the exact old job row, is repeatable and creates no fake evidence.
- `internal/gateway/generation_execution_test.go`: encryption, large seed,
  manifest-family matching, sparse asset roles, no disabled LoRA inventory,
  digest/job binding, source deletion, permissions, exact HTTP graph equality,
  restart after confirmed/uncertain sends, and transaction rollback.
- `internal/gateway/generation_dispatch_integration_test.go`: shared dispatch
  regression, quota retention, response loss, rejection, cancellation and
  dispatch/resource-release concurrency. The fixture captures the actual POST
  graph; it does not run a model.

## Not Yet Proved

This increment does not attest to bytes loaded by ComfyUI, inspect installed
model hashes, measure final media dimensions/FPS, implement compatibility diffs
before repeat, or provide separate postprocessing jobs/limits. These remain
required F09 work, not optional follow-ups. Source metadata is not itself a
verified hash of the source media. The graph may reference nodes in branches
that were never executed; the component list is labelled as references.

No frontend surface changed in this increment, so no new visual-acceptance claim
is made. Production, ComfyUI, GPU execution and mining were not modified. Tests
use a separate tmpfs PostgreSQL without published ports and fake HTTP ComfyUI.
The temporary `gateway-generation-evidence-db-20260907` container and
`gateway-generation-evidence-test-net-20260907` network were removed after all
checks. The pre-existing module cache was retained; no new preview was required
for this backend-only increment.
