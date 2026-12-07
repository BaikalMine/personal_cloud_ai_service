# F06: persisted review and comparison

Date: 2026-09-06. This extends the
[real-photo pilot](VISUAL_EVALUATION_PILOT_2026-09-06.md), not its quality claims.
No real model was called and no model baseline or actual human review was created.
Production services, GPU scheduling and assistant defaults were not changed.

## Delivered

`cmd/visual-eval-review` is an offline command with three actions: `template`,
`validate`, and `compare`. The
[operator guide](../VISUAL_EVALUATION_REVIEW.md) describes the workflow and limits.

Templates preserve the twelve cases and each exact numbered corpus criterion.
They contain no approvals or automatic judgments. A complete review requires an
actual reviewer/date, model SHA256 plus provenance note, explicit annotation
approval state, exhaustive claim-review attestation, criterion judgments and
evidence notes. These are reviewer assertions, not cryptographic identity proof.

Claims cite an exact excerpt from output, reference summary or reference-use
fields, and the relevant supplied asset. The checker rejects changed corpus/
report binding, missing/duplicated/reordered cases or criteria, source mix-ups,
unknown verdicts, empty evidence and duplicate claims. Unconfirmed execution is
not quality evidence; a report cannot continue dispatch after such an outcome.
Validation checks report roles, modalities, request-policy and execution fields
against the corpus and production response contract.

Comparison retains each surface and criterion, counts supported/contradicted/
unverifiable/disputed observations, and reports policy and latency independently.
It detects every criterion downgrade and increased unsupported claims; gains in
other cases do not cancel those regressions. Precision has no value when there
are no claims or unresolved claim disputes. Integer fractions drive regression
checks, not rounded presentation metrics.

No observed regression differs from a candidate satisfying every reviewed
criterion. Missing approval, unsuccessful execution, zero comparable photo
observations or disputes prevent a positive conclusion. The strict command gate
also requires all candidate criteria met and no unsupported/disputed claims.
Existing failures can remain non-regressing but still fail that stricter gate.
An adverse comparison is saved before a gate returns nonzero; existing files
are never overwritten. The corpus fingerprint is unchanged from the pilot:
`3ee94217993547989a3f5bbd52683679c849a370e2c3b9dbf11cee334aaaace1`.

## Verification

Pinned Go 1.26.5 Alpine, source mounted read-only for tests, Docker `--network none`,
no database URL, no production mounts, no published ports and no GPU devices.
Only HTTP loopback fixtures are used.

1. `go test ./internal/promptassistant ./cmd/prompt-assistant-eval
   ./cmd/visual-eval-review -count=3`: passed. Nine new top-level tests add review
   binding, 30 invalid-evidence subcases, seven comparison outcomes, and the
   complete CLI template/validate/compare workflow including failure gates and
   non-overwrite. Existing corpus and assistant tests also ran.
2. `go test ./... -count=1`: passed. PostgreSQL-dependent integration tests were
   not run against a database; this does not renew database acceptance evidence.
3. `go vet ./internal/promptassistant ./cmd/prompt-assistant-eval
   ./cmd/visual-eval-review`: passed.

Tests fabricate clearly labelled reviewer/model evidence exclusively inside
temporary test data. They prove algorithm and CLI behavior, not photo-description
quality, model provenance, human agreement or a real non-regression result.
No user-facing UI changed; browser checks were not repeated. Native Windows
execution of the new review CLI was not tested in this slice.

## Remaining Acceptance

F06 still needs independently checked annotations and image provenance, genuine
baseline/candidate runs under an approved GPU window, real reviewer evidence,
variance/held-out evaluation and the resulting comparative report. The second
photo's historical CC0 provenance limitation remains documented in the corpus.
The evaluator does not itself enforce GPU admission or select/deploy a model.

The earlier F04 real-GPU approval request remains outstanding. Completing these
offline tools does not close F04, F06, deployment acceptance, or the full product
and redesign plans. Other independent backlog work can proceed meanwhile.
