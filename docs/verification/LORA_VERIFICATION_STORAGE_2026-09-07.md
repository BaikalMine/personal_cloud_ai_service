# LoRA Verification Storage Stage

Status: implemented and locally verified. This is infrastructure for the full A/B flow,
not a completed user-facing verification feature. F08/D07 remain open.

## Implemented

- `domain/lora_verification.go`: versioned prompt/seed cases, canonical nonzero
  weights at 0.05 increments in [-4,4], explicit per-case baseline, deterministic
  member layout, exact decimal seeds in the supported 50-bit generation range,
  canonical digest and rejection of duplicate/empty/oversized plans. Total 2-20
  images, one to four tested weights, at most ten cases.
- `gateway/lora_verification.go`: pure candidate-value expansion. Only the tested
  adapter changes inside each case; the baseline clears its name and both MODEL
  and CLIP weights, clears other optional adapters, batch/assistant state and
  parent lineage while retaining common recipe settings and input references.
- Migration 74 adds distinct `lora_verification` batch mode, source/plan metadata
  and explicit child membership. The encrypted plan is opaque to storage; actual
  encryption and confirmation binding still belong to the pending Gateway flow.
- `CreateGenerationBatch` records metadata/members and reserves normal image quota
  in its existing serializable transaction. It rechecks current account scope,
  source owner/completion, recorded profile and artifact identity. Generic batch
  parsing and candidate construction reject the new special mode.
- Retries of a committed verification require the same request digest/source/model
  and artifact identity; cross-kind request reuse conflicts. Retrying an already
  committed request still resolves after source deletion, without new quota.
- Owner-scoped read/list supports bounded pagination, retained training provenance,
  dataset snapshot identity, encrypted plan and immutable member public IDs.
  Deleted source/job FKs become null; member state is explicitly `missing`.
  A final guard rejects incomplete membership instead of returning an empty plan.
- Batch read projections count missing verification members separately. Terminal
  comparisons with deleted images cannot appear forever queued or fully successful.

## Current Evidence

`go test -p 1 -count=1 ./...` passed against disposable PostgreSQL, including
rollback on child failure, source isolation, revocation/expiry, total quota,
concurrent same-request retries, tombstones and readback through a new Store
instance. Invalid prepared layouts cannot reserve quota; malformed metadata and
member values are rejected by SQL constraints. Incomplete saved membership is
rejected instead of being presented as a valid comparison.

Review found and fixed near-zero nonzero weights that rounded to a baseline.
Positive and negative cases are covered, along with malformed member matrices.
An additional migration test upgrades from version 73 twice and verifies exact
JSONB snapshots of existing seed/parameter batches and their child job, without
inventing historical verification records. The final focused database/domain/
store/gateway run passed after that test was added.

`go vet ./...` passed. Targeted `go test -race -p 1 -count=1 -run LoraVerification`
passed for domain, store (with PostgreSQL) and gateway, including concurrent
idempotent retries. `scripts/test.ps1` includes the new migration and persistence
tests; PowerShell syntax and scoped diff whitespace checks passed.

No production database, running agent, ComfyUI, GPU job or mining process changed.
No UI acceptance is claimed for this backend-only stage.

## Next Work

The temporary database `gateway-lora-verification-testdb-20260907` and its isolated
network `gateway-lora-verification-tests-20260907` were removed after verification.
They had no published host ports. Image `ai-gateway-thumbnail-tests:20260907`
and cache `gateway-f08-gocache-20260907` remain available for subsequent checks.

Implement owner-scoped quote/confirmation and enqueue endpoints with actual
plan encryption, source reinspection, generation preparation and signed request
binding. Add persistent history/detail and full-image paired comparison UI,
ordinary queue/cancellation and no accidental submission/replay. Current generic
batch UI must explicitly label this mode before user-facing rollout. Follow
`LORA_VERIFICATION_DESIGN_2026-09-07.md`; retain the entire F08/D07 scope.

The earlier Use-only demo remains at localhost:18091 and does not contain this
new A/B feature. The complete roadmap remains authoritative in
`IMPLEMENTATION_PROGRESS_2026-09-05.md` and its referenced product/redesign plans.
