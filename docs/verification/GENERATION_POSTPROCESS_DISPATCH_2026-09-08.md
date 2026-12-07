# F09 Postprocess Common Submission

## Scope

This increment connects accepted, quota-reserved and explicitly queued
postprocess children to the existing generation dispatcher. There is no separate
submission transport, recovery loop, mining policy or quota-commit mechanism.
No public producer, UI action, automatic queue publication or rollout is added.

Ordinary generation, batches, repeats and LoRA checks retain their preparation
path. Both preparation branches join `submitComfyPrompt`, GPU admission, mining
pause, durable submission marker, prompt binding, quota commit and recovery.
The ordinary immediate projection now uses the same existing helper as recovery.

## Execution Evidence

Postprocessing uses execution snapshot version 2, with a dedicated typed payload:

- The exact confirmed plan and digest, owner/request identity and retained source
  job/media IDs, including decimal strings outside JavaScript's integer range.
- The actual verified input names, tracked asset IDs, byte sizes, SHA-256 and
  readback times. Logical quote names are not substituted for runtime paths.
- The actual graph after common output-prefix attachment. Validation rebuilds
  the allowlisted graph from the bound source, plan and runtime inputs.
- Fresh schema/file observations, including a verified RIFE file when required,
  with the confirmed file digest preserved.
- Intended output sink 6, source lineage and observed sensitivity.

There is no seed, sampler, model family or ordinary resolved generation form.
Version 2 is rejected for ordinary jobs; postprocess jobs reject version 1.
The passport endpoint omits the database seed placeholder for this purpose.
Legacy ordinary evidence keeps its version-1 decoder and projection.

The final callback rechecks the receipt, current schemas, component files and
complete input readback. The common marker transaction then locks and checks
the current job/claim, reservation, account, receipt and retained source access
before recording submission and evidence atomically. A missing execution record
cannot enter the postprocess submission lane. The transaction also preserves a
new sensitivity observation that arrived after the external checks.
Cancelled preparation follows the existing cancellation lifecycle. A late
attempt does not fail a replacement claim or a prompt already bound by recovery;
an expired pre-send claim is postponed without releasing the reservation.

These are observations of files and submitted intent. They do not attest which
bytes a later GPU node loads, prove transformed output dimensions/cadence, or
verify audio preservation. Those gaps remain explicit in the snapshot.

## Projection And Outputs

Normal and recovered acknowledgements use a distinct encrypted content-event
projection with operation/plan/lineage, without invented prompt/seed/sampler
metadata. Sensitivity combines the snapshot and the final receipt. Projection is
idempotent and allows ordinary output archival to link to the child job.

The shared status reader selects only node 6 for postprocessing. Intermediate
LCColorMatch previews cannot become managed results. Success requires terminal
success and one output-storage file classified as the expected image/video type
by the existing output descriptor parser. This is not full byte decoding. Missing,
temporary, wrong-type or multiple final files, failed execution and partial
history do not expose a completed result. Direct ComfyUI ownership bookkeeping
still has its separate role; it is not gallery final-output selection.

No ordinary `quick_generation_variants` row is fabricated. Its current consumer
expects ordinary form parameters, so typed gallery/history/task projections and
their actions must be implemented before exposing this producer. This is an
explicit remaining product requirement, not a claim that the gallery is finished.

## Verification

An isolated tmpfs PostgreSQL 16 database and HTTP fixture exercise real source
decoding, multipart upload/readback, common dispatch and stored evidence. The
fixture returns retained PNG bytes for archival; it does not execute the graph or
pretend those bytes prove an upscale. Tests cover confirmed and lost responses,
restart recovery, no duplicate prompt, GPU waiting and reservation retention,
file reuse after waiting, idempotent projection and output filtering/archival.

Unit tests cover image/video evidence, exact IDs, actual output prefixes and
runtime paths, file observations, absence of fake generation fields and drift
in purpose/source/input/hash/read time/parent/sink/confirmation/submitted graph.
Final-gate tests cover readback mutation, unavailable schema, revoked account,
cancellation, hidden source, released quota, expired claim, missing evidence and
sensitivity first observed by the marker transaction.
Cancellation, replacement/expired claims and a concurrently bound prompt are
covered by late-attempt settlement tests.

Two full `go test -p 1 -count=1 ./...` runs with PostgreSQL passed. The first
targeted race run for `Postprocess|GenerationDispatch|GenerationExecution` passed
in gateway and store. A second full run passed with gateway 66.700s, database
19.577s and store 20.612s. After the final late-attempt settlement change, the
targeted race run passed again (gateway 34.830s, store 13.066s). `go vet ./...`
passed with networking disabled. Final `gofmt -l` returned no filenames and the
tracked whitespace check passed under the repository's normal line-ending policy.

All test commands finished. Network inspection showed only the temporary database,
then `gateway-f09-dispatch-db-20260908` and `gateway-f09-dispatch-tests-20260908`
were removed. No required test process or database remains running. No browser
or real GPU acceptance is claimed by this backend increment.

## Remaining Work

Bounded HTTP quote/confirmation/publication/recovery APIs, typed gallery/task
views and repeat/use behavior, user confirmation UI, reconciliation of ambiguous
input-upload holds, real transformed-file/audio/GPU acceptance and release gates
remain open. Source audio is not yet fully decoded by admission. Complete F09 and
the roadmap/redesign goal are not finished. Production, running ComfyUI, mining,
preview servers and Windows launch configuration are unchanged.
