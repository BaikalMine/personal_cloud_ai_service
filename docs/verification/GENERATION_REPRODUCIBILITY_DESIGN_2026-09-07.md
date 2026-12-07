# F09 Generation Reproducibility and Postprocessing

The acceptance boundary is the complete F09 requirement in
`../PRODUCT_ROADMAP_2026-09-05.md`, with the inspector/reuse presentation in D05.
An encrypted graph snapshot alone is not completion of F09.

## Required End State

| Requirement | Evidence that will prove it |
| --- | --- |
| Manifest version and resolved execution | Exact graph/manifest/definition persisted before network submission; comparison against actual HTTP body; recovery reads saved resolved input |
| Actual model and LoRA names/hashes | Host-side bounded, authenticated inspection of referenced installed files, stable-file checks, explicit missing/unavailable/replaced states; no filename-derived hashes |
| Asset roles | Preserve actual input slots, upload/gallery identity and roles; owner checks and retained source identity after deletion; distinguish client metadata from verified byte identity |
| Repeat compatibility | Compare saved execution with current manifest/definition/components and display differences before launch; explain missing components; an explicit new operation must not silently claim bit-identical repeat |
| Improve Result | Separate action on an eligible existing result; only installed compatible upscale/interpolation/color operations; never run the original main sampler again |
| Derived lineage | Independent persistent child job with exact source media/job identity, including unavailable/deleted source states; no substitution of a newer result |
| Limits and queue | Explicit quote/confirmation and current permissions, own reservation/commit/release, durable GPU admission, lost-response recovery without duplicate execution |
| Exact output dimensions/FPS | Requested target and measured completed-file dimensions/FPS shown separately; preserve original media; test actual output files, not only mocked metadata |
| Results UI | Owner-scoped inspector with human labels, expandable technical evidence, compatible reuse/improve targets, both themes and responsive/keyboard behavior |

## Architecture Decisions

- Preserve the existing generation dispatcher, quota system and GPU coordinator.
  Evidence capture belongs inside the existing pre-network submission callback,
  after final output prefixes have been attached. Save evidence and the dispatch
  marker atomically; failure must prevent submission.
- Keep encrypted execution evidence separate from the form payload and derived
  content/variant projections. Do not reconstruct past evidence from today's
  workflow. Older records explicitly lack a snapshot.
- A saved graph proves the submitted request, not the execution of every graph
  branch or the bytes in ComfyUI's model cache. File observations and execution
  acknowledgments must retain their source/time and must not overstate certainty.
- Reuse current manifest and compatibility helpers. Store the manifest content
  and definition digest as well as human version, since code can change without
  a version bump. A built graph digest captures builder behavior too.
- Host inspection must be scoped to configured model/input roots and relative
  names already used by an authorized job. No arbitrary path-reading API. New
  repository code is not permission to restart or alter production ComfyUI.
- Postprocessing uses a separately built allowlisted graph from an authorized
  source asset, not a trimmed arbitrary client graph. Unsupported operations
  stay unavailable. Do not replace postprocessing with full resampling because
  that is easier to route through the current UI.
- Preserve existing recipes/retry compatibility while introducing explicit
  saved-versus-current checks. Legacy jobs remain usable with visible uncertainty,
  but cannot be labelled fully reproducible.

## Current Work Map

`generation.go` prepares ordinary jobs. `generation_batches.go` owns shared
dispatch for ordinary/batch/LoRA-check generation. `submitComfyPrompt` adds unique
output prefixes then invokes its guarded callback before HTTP. F09 evidence must
cover that common path rather than only one entry point.

`generation_job_executions` (migration 76), `store/generation_execution.go` and
`gateway/generation_execution.go` provide the first implementation increment:
encrypted submission snapshots and owner-scoped `/generate/jobs/passport?job=ID`.
`generation_jobs.go` uses recorded resolved input for recovery projections when
available. Evidence lifetime follows the generation job.

Existing `generationSavedPayload` remains a form payload, not execution proof.
`handleGenerationJobRetry` returns those values for editing. The separate
checked-repeat flow now compares saved/current conditions, requires an explicit
confirmation and uses a durable receipt/fence before ordinary dispatch; see
`GENERATION_REPEAT_2026-09-07.md`. Editing a copy is still not a repeat submission.

Migration 78 and `mediaprobe` add encrypted, owner-scoped observations of archived
output files; the passport lists these separately from pre-submit evidence.
`GENERATION_OUTPUT_MEASUREMENTS_2026-09-07.md` defines coded dimensions, rational
average FPS, rotation/SAR, byte identity, native resource bounds and cache access.
No full-frame decode or constant-FPS guarantee is claimed. The inspector UI is
now implemented and locally verified by `RESULTS_WORKSPACE_2026-09-08.md`.
`GENERATION_POSTPROCESS_DESIGN_2026-09-08.md` records the initial pure planner,
allowlisted graph and observed installed-node contract. Independent postprocess
jobs, verified source decoding, quotas, UI and actual output acceptance remain
required work; the planner alone does not provide the Improve Result action.

Selected host boundary: the existing authenticated Windows training agent, with
a separate read-only generation component endpoint and explicit per-kind model
roots. It does not reuse the artifact-only API or modify ComfyUI. The Gateway
opt-in flag waits for completed observations before GPU admission. Observations
describe configured disk files, not the runtime model cache. See
`GENERATION_COMPONENT_INSPECTION_2026-09-07.md` for the cache and rollout contract.

## Verification Strategy

Use temporary PostgreSQL, a fake ComfyUI HTTP service and isolated UI previews.
Test migration from 75, exact outgoing graph equality, large seed precision,
encryption, ownership/permission loss, rejected/uncertain submissions, stale
tokens, rollback and restart. Then extend to authenticated host file inspection,
repeat drift, source deletion, isolated actual media processing, mixed queue and
quota cases, and the full browser flow. Production/GPU acceptance and release
remain explicit later gates, not inferred from fixture success.
