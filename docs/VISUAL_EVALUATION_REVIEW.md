# Offline visual evaluation review

`cmd/visual-eval-review` creates an unscored review template, checks completed
review evidence, and compares two reviewed runs. It never calls a model, queries
a database, allocates GPU admission, or changes assistant defaults. Real model
reports must first be collected in an operator-approved window using the
[visual evaluation runner](PROMPT_ASSISTANT_EVAL.md#real-photo-pilot-f06).

The examples below refer to future real reports. There is no real baseline or
completed human review checked into this project. Synthetic test judgments are
only in Go tests and must not be promoted into acceptance artifacts.

## Prepare a review

From the repository root, with Go or the repository's pinned Go container:

```powershell
go run ./cmd/visual-eval-review -action template `
  -report artifacts/prompt-assistant-eval/baseline.json `
  -output artifacts/prompt-assistant-eval/baseline-review.json
```

The template contains every case and every numbered criterion from the validated
corpus. All successful cases start `pending`; no claims, reviewer identity,
approval, model digest or date are invented. An unsuccessful/unconfirmed case is
`not_evaluated`, including an otherwise parsed answer without `done=true`.

Review the images and production-visible output against the
[corpus guide](../internal/promptassistant/testdata/visual-v1/README.md). Output
and reference summaries are postprocessed by the same parser as the production
assistant; this is a product-output evaluation, not a raw-token benchmark.

Complete the review file with:

- `reviewer` and `reviewed_at` (RFC 3339 timestamp) identifying the actual reviewer.
- `model_digest` as the full lower-case 64-character SHA256, without a `sha256:`
  prefix, and `model_digest_evidence` explaining the corresponding model/runtime
  evidence. Confirm the model mapping before and after a run, including mutable
  tags. A label such as `latest` alone is not version evidence.
- `annotations_approved` and `annotation_note` recording independent review of
  the exact corpus. Keep false if unresolved; if expected facts need changing,
  revise the corpus and collect a new baseline instead of silently changing the
  review criteria. Image-source/licensing checks remain separately required.
- For each successful case, `status: reviewed`, every criterion judgment and its
  evidence note, and an exhaustive list of concrete visual claims. Set
  `claims_complete: true` only after inspecting all output and reference fields.
- Set the document's `status: complete` only after that review is finished.

Criterion verdicts are `met`, `partial`, `not_met`, or `disputed`. There is no
`not_applicable` escape hatch for the pilot's fixed criteria. Failed execution
keeps `not_evaluated`, no claims, and `claims_complete: false`; acknowledge it as
an execution failure, not a visual success.

Each claim records `source` (`output`, `reference_summary`, or `reference_use`),
an exact `excerpt` from that field, its `asset_id`, a verdict, and a short evidence
note. Reference fields also require the exact `reference_id`, such as `Picture 2`.
Do not combine unrelated assertions into one claim or count identical claims
repeatedly within one field. Requested changes/actions belong to the intent
criteria, not to observed-photo precision.

Claim verdicts are `supported`, `contradicted`, `unverifiable`, and `disputed`.
Supported/contradicted claims must cite an image actually supplied to that case.
A reference-summary claim must cite that reference's image, not a different
photo. Unseen audio/video contents can only be assessed as unverifiable/disputed
with no image asset. Do not treat absence from the corpus blacklist as support.

```powershell
go run ./cmd/visual-eval-review -action validate `
  -report artifacts/prompt-assistant-eval/baseline.json `
  -review artifacts/prompt-assistant-eval/baseline-review.json
```

Validation checks completeness, exact report/corpus binding, case/criterion
identity, source excerpts and input contracts. It cannot verify the semantic
truth of a judgment, the reviewer's identity, or the model digest attestation.
A successful validation is not a model-quality pass. Independent review and
runtime provenance remain the operator's responsibility.

## Compare reviewed runs

Create and complete the candidate review in the same way, without looking at
model labels where practical. Then:

```powershell
go run ./cmd/visual-eval-review -action compare `
  -baseline-report artifacts/prompt-assistant-eval/baseline.json `
  -baseline-review artifacts/prompt-assistant-eval/baseline-review.json `
  -report artifacts/prompt-assistant-eval/candidate.json `
  -review artifacts/prompt-assistant-eval/candidate-review.json `
  -output artifacts/prompt-assistant-eval/comparison.json `
  -require-clean-review
```

All outputs are new files; an existing report/review/comparison is never
overwritten. JSON reads are bounded, unknown fields and trailing data are
rejected. A review binds the canonical report JSON and validated corpus with
SHA256. Formatting alone does not break binding; changing a response, policy,
case, measurement or corpus does. This is an integrity check, not a signature or
tamper-proof audit service.

The comparison keeps each of the eight product surfaces and all case criteria
separate. It includes evidence hashes, reviewer/model metadata, per-case policy,
latency, supported/contradicted/unverifiable/disputed claim counts, precision and
each criterion's before/after verdict and notes. Latency is descriptive; there is
no unmeasured performance threshold or global visual score.

- `regression`: any previously successful case fails, any criterion worsens,
  contradicted/unverifiable claim counts increase, or visible-claim precision
  decreases. Improvements elsewhere cannot cancel these findings.
- `inconclusive`: no observed regression was found, but approval, successful
  execution, comparable photo observations or resolution of disputes is missing.
- `no_observed_regression`: all compared evidence is complete and no regression
  was found in this one reviewed corpus run. This alone can preserve an existing
  failure and does not mean the candidate is correct.

Precision is supported / (supported + contradicted + unverifiable). With no
claims, or with disputed claims, it is null, not 100%. Fraction comparisons use
integer counts rather than rounded presentation values. Image cases without
comparable precision remain inconclusive; text-only controls are exempt from
photo-precision completeness.

`-require-no-regression` returns failure for both regression and inconclusive
evidence. `-require-clean-review` also requires every candidate criterion to be
met and no contradicted, unverifiable or disputed visual claims. Either gate
saves a valid comparison artifact before returning failure. Without a gate flag,
the command can save an adverse comparison for inspection without treating it as
a process error. Malformed/incomplete reviews fail before comparison generation.

This is a single-run, reviewed-corpus comparison. It neither measures variance
nor proves generalization, privacy compliance, deployment readiness or improvement
on held-out cases. Do not replace a model from one favorable run. F06 acceptance
still needs genuine baseline/candidate evidence and independent review, and the
broader release requires its other functional/GPU/browser gates.
