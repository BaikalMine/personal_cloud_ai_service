# Persisted LoRA A/B Verification

Status: storage and the [quote/submission/comparison surface](LORA_VERIFICATION_2026-09-07.md)
are locally verified. Extends F08/D07, without replacing quality acceptance,
exact-snapshot Train Again, the training-step redesign or rollout requirements.

## Contract

An explicit test plan contains prompt/seed cases and one to four nonzero adapter
weights. Every case expands to a no-adapter baseline followed by the same weights,
with identical model, prompt, seed, input references and generation settings.
The baseline clears the tested adapter name and both MODEL/CLIP strengths; other
optional user adapters must not contaminate a fresh verification plan.
Mandatory workflow adapters remain part of the selected recipe and must be
disclosed separately from the tested adapter.

Use the ordinary durable generation batch queue, cancellation and quota
reservation. Add a distinct `lora_verification` mode, never emulate it as a
random-seed batch or an ordinary one-dimensional parameter range. The generic
batch submission route must reject the special mode. Only the owner-scoped LoRA
verification submission flow may construct it after rechecking source evidence.

Persist the encrypted requested plan, its digest, recorded training identity,
adapter/profile hashes, model ID and explicit child membership in the same
transaction as the normal batch and all quota reservations. No partially created
comparison or partially reserved quota is acceptable. Keep child public IDs and
positions if individual jobs are subsequently removed; never reconstruct old
membership from current prompt text, current files, or latest dataset state.

Idempotent retries must resolve only the same owner, source and plan digest.
A request ID reused for a different plan is a conflict, not a successful response
for unrelated work. Recheck account/training/generation rights and source identity
under the reservation transaction. Prepared jobs still use their normal dispatcher
and persist individual resolved payloads.

## User Surface

The existing LoRA inspector is the entry; Check opens an object-scoped test setup.
The first decision is model, then prompt/seed cases and weights. Reuse current
Go templates, controllers, native inputs and shared neutral/mint/cyan/coral tokens.
Do not introduce a landing page or another independent GPU queue.

Before enqueueing, show the exact number of image generations, applicable quota
cost and current remaining limit, with time only when a meaningful estimate is
available. Changes invalidate confirmation. Opening either card or setup never
submits work. Unknown submissions recover by the same request ID.

The saved comparison groups full images by prompt/seed, with baseline first and
weights clearly labelled. Review criteria include subject, background, detail,
lighting and overall quality. Failures/missing outputs are visible members, not
silently removed columns or fabricated results. History survives reload and is
linked from the LoRA card and normal task/batch surfaces.

## Verification Gates

Domain: deterministic layout, exact seeds, duplicate/invalid cases, bounded counts,
canonical finite weights, baseline isolation and identical pair settings.
Storage: atomic create/reservation, idempotent retry and conflicting reuse, owner
isolation, stale source/rights rejection, restart/readback, deletion tombstones,
rollback on a child failure and no double quota charge.
Gateway/UI: source reinspection, quote/confirmation binding, no GET submission,
late replies and edit conflicts, reload recovery, ordinary queue/cancellation,
full-image comparison, both themes and 320/390/768/1440/1920 px, Firefox/WebKit.

Real GPU quality acceptance and production rollout stay explicit separate gates;
synthetic fixtures cannot prove trained-adapter quality.
