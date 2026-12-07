# Postprocess Atomic Publication

Date: 2026-09-08. F09 remains open. This increment implements the store operation
for publishing an already accepted child, not the HTTP confirmation handler,
background publication recovery or user-facing processing dialog. No production
deployment, ComfyUI changes, upstream submissions or actual GPU runs occurred.

## Contract

`Store.PublishGenerationPostprocess(ctx, userID, requestID)` requires an accepted
version-1 receipt and the original child. It checks owner, request linkage,
correlation/public IDs, workflow, media family and exact encrypted payload.
Pending/cancelled quotes cannot publish. Missing/deleted children return
`sql.ErrNoRows`; the receipt retains the original public ID and no replacement
is created. The caller must use that receipt to represent deleted children.

The operation locks the child before its owner, matching shared quota and
cancellation code. For an unpublished waiting child, current owner permissions,
account expiry and retained-source identity/availability are checked under locks.
An accepted quote's expiry does not invalidate its already committed consent.
Newly observed sensitivity is retained in the receipt. Quota reservation and the
shared dispatch queue timestamp commit in the same transaction. Any failure rolls
back both. Existing public quota/queue methods retain their transaction wrappers;
their extracted private helpers accept an existing transaction without committing.

Already published, cancelled, released, closed, bound, submission-started or
non-waiting jobs are not recharged or republished. Retrying returns the existing
job and reports no new publication. Claim tokens and queue timestamps are not
replaced. The method does not upload input or contact ComfyUI.

The operation is recovery-capable but NOT yet called by a server recovery loop.
Transient failures leave durable consent and the same unpublished child available
for another attempt. Permanent permission/source/quota failures are returned,
not silently converted to a new job; the upcoming orchestration layer must settle
these failures using conditional state transitions without racing cancellation
or another successful publication.

## Verification

- Initial Postprocess store/PostgreSQL run passed (16.482s).
- Full `go test -p 1 -count=1 ./...` with isolated PostgreSQL passed: gateway
  68.548s, store 25.889s, database 20.585s, all other packages passed.
- Targeted race run for Postprocess, GenerationDispatch and QuickGeneration
  passed: store 18.755s, gateway 34.213s.
- Tests cover 12 concurrent same-child publishers for image/video, exactly one
  reservation/publication, common queue claim exclusivity, retained claim tokens,
  consent expiry after acceptance and recovery through a new Store instance.
- An injected SQL trigger rejects the queue update after quota accounting.
  Neither quota nor queue changes persist, and a subsequent attempt succeeds
  with the original child.
- Two children compete for one daily quota slot; exactly one is published and
  reserved. Twelve publication/cancellation races leave no claimable cancelled
  work and no quota after the common release path; retry cannot recharge it.
- Source/account expiry, revoked rights, changed source/payload/workflow, unbound
  request, quota exhaustion, absent consent, foreign ownership, deleted child,
  cancellation, release, dispatch closure, submission and terminal state fences
  are exercised.
- Sensitivity observed at publication survives later removal from the source.
  This final addition postdates the full run. Final Postprocess race run passed:
  store 18.892s, gateway 25.540s. Final `go vet ./...` passed with networking
  disabled; read-only `gofmt -l` was empty for all four changed Go files.

Test infrastructure: `gateway-f09-publish-db-20260908` on the dedicated network
`gateway-f09-publish-tests-20260908`, PostgreSQL16 with tmpfs data and no host
ports. Test containers mounted project sources read-only. The test DB and network
were removed after final checks; network inspection showed only the test DB.

## Next

Add bounded explicit HTTP confirmation with fresh source/schema/component
validation, then connect this operation to confirmation and server-side recovery.
Keep quote/status/discard read-only for accepted receipts. Add race-safe permanent
failure settlement, the processing dialog, unknown-upload reconciliation, real
GPU/audio/output acceptance, and the remaining F09/release matrix.
