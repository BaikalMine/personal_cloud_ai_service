# LoRA Library and Source Handoff

Status: library/card implemented and locally verified; see
[the acceptance record](LORA_LIBRARY_2026-09-07.md). Generation handoff is now
implemented; see [its verification record](LORA_USE_2026-09-07.md).
The server passport is locally verified separately.
Extends F08/D07, not a replacement for A/B verification or the remaining roadmap.

## Product and Direction

AI Gateway is an existing private creative workbench for image/video creators.
This surface is an object library and detail inspector, not a new-training landing
page. The first decision is which saved LoRA or dataset to continue with. Success
means opening the correct result, seeing its actual provenance and explicitly
using it in an available generator without launching work or losing edits.

Keep the Go templates, vanilla controllers, Lucide icons, Manrope, existing shell
and neutral/mint/cyan/coral theme roles. Replace the long empty form as the default
entry, not the functioning dataset/caption controller. Use a compact list with an
unframed detail area; on phones, selection opens a detail state with Back. Stable
44px controls, wrapped long names and contain-fit media are required. A small
dataset-frame thumbnail is labelled as such; it must not masquerade as a LoRA
verification result. Technical hashes belong in an expandable passport, not the
main action row. Empty/error/offline/revoked states must have a recovery path.

## Entry and Existing Contracts

- Default `GET /train-lora`: library with My LoRA / Datasets views.
  Explicit `dataset`, `version` or `new=1` query opens the existing editor.
  POST validation failures retain the submitted editor, not a blank library.
- Existing editor: `internal/gateway/templates/lora_training.html`; main GET
  handler and render/POST paths: `internal/gateway/lora_training.go`.
  Preserve `/preview/lora-training` editor fixtures; add a separate library
  preview instead of silently changing existing dataset/caption tests.
- Reuse owner-scoped task pagination for the LoRA list:
  `/api/tasks?kind=lora_training&state=...&search=...&limit=...&cursor=...`.
  Response fields are `tasks`, `total`, `revision`, `next_cursor`, `access`.
  Details provide the training JSON and exact recorded source-version link.
- `/api/lora-training/passports/{id}` provides the trigger, requested parameters,
  snapshot availability and execution evidence. Requested seed is a decimal
  string; never convert a historical 63-bit seed through JavaScript Number.
- Existing dataset API and exact `?dataset=` / `?version=` links remain the owner
  of saved sets. Do not add another dataset entity or substitute the latest set
  when a recorded source has disappeared.

## Exact Adapter Identity

`loratraining.ArtifactRelativeName` now shares the existing installation layout
between the worker and Gateway handoff: `Trained/Krea2/...` or
`Trained/Flux2-Klein/...`, with the historical sanitized owner and hash suffix.
The worker uses that helper; focused loratraining/trainingagent tests passed,
including synthetic installation. This preserves paths, not a new authorization
scheme. The helper alone never proves ownership or current file identity.

Gateway submission already passes `job.UsernameSnapshot` as the agent's Owner.
Resolve an owner-scoped completed job first, bind its actual artifact, then match
the complete normalized reference in the live generation catalog. A basename
match is insufficient. Missing, stale/offline or conflicting evidence must not
be presented as confirmed availability. Legacy evidence remains explicit.

`generation_models.go` exposes `comfyGenerationModels`, typed model IDs, family,
dependency availability, and exact `LoraGroups` / `FluxLoraGroups` entries.
Family labels alone must not imply that every Flux2 variant is compatible with a
Flux2-Klein adapter; compatibility needs the actual supported architecture/version.

## Use Handoff Contract

- A typed source such as `/generate?lora_job={id}&lora_model={modelID}` opens only
  editable generation parameters. Validate owner, training/generation rights,
  model and exact adapter availability server-side; no generation POST on open.
- Reuse `static/generation-job-source.js`'s load/late-response/conflict/keep/retry
  controller. Extend its identity contract with an explicit source kind and ID.
  A training ID must never become a generation `parent_job_id`.
- Source setup is near the end of `static/generate.js`; preserve the existing
  edit-job handoff, server draft loading, page pause/resume and submission guard.
  Reject conflicting source query parameters. A user edit made while loading
  still requires Replace or Keep instead of an automatic overwrite.
- `applyGenerationDraft` validates scenario, workflow, model and adapter choices
  before modifying fields. If a fresh LoRA setup resets the form, reset only after
  these checks. Clear unrelated media, assistant/batch state and other adapter
  slots. Use exact `lora_N`, `lora_model_strength_N`, `lora_clip_strength_N` fields.
  The chosen weight remains editable; importing a LoRA is not a quality claim.

## Verification and Remaining Work

Test list pagination, saved selection, stale detail replies, access loss, source
expiry, missing legacy evidence, exact namespace matching, compatible model
selection and parameter handoff without submission. Exercise both themes at
320/390/768/1440/1920px and representative Firefox/WebKit flows. Inspect rendered
screenshots; preserve dataset and caption-panel regressions.

A/B still needs explicit prompts/seeds/weights, run count and budget before submit,
ordinary queued generation batches and persisted comparison membership. The
baseline must truly omit the adapter, not leave a nonzero CLIP weight. Opening a
card cannot launch a test. Full-image comparison and Train Again with the exact
source snapshot remain separate unfinished F08/D07 requirements.

Local verification infrastructure: `ai-gateway-thumbnail-tests:20260907` contains
Go 1.26.6, FFmpeg and module dependencies; `gateway-f08-gocache-20260907` retains
the disposable Go build cache. The preceding server-stage test database/network
were removed. Current read-only LoRA library demo is on localhost port 18090;
production and real GPU execution remain untouched.
