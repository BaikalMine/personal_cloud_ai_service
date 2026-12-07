# Checked Generation Repeat

Status: implemented; final acceptance is tracked in `GENERATION_REPEAT_2026-09-07.md`.
F09 repeat, shared entry points toward D05.
The complete result-library redesign and postprocessing remain separate work.

## Product And UI Gate

- Project: established private creative workbench, now in a staged redesign.
- Users/objects: creators inspect one completed generation, its source materials,
  workflow and component files, then choose whether to create a new job.
- Surface: object action dialog from generation history or a result viewer.
- First decision: repeat the saved run under current conditions, or edit a copy.
- Success: visible actual differences and a confirmed single durable enqueue.
- Recovery: exact request-ID lookup after connection loss; no automatic resend.
- Mobile: native full-screen dialog, scrolling facts and reachable fixed actions.
- Foundation: existing server templates, shared tokens, Manrope, native dialog;
  no new framework or independent visual system. Quiet neutral/mint workbench.
- Primary vocabulary: result, recipe, model, source image, changed, unavailable.
  Raw graph paths and digests are secondary expandable technical evidence.
- Risks: automatic repeat, stale confirmation, altered draft, huge seed rounding,
  inaccessible close/submit, long filenames, cached bytes presented as execution.
- Verification: database/HTTP/source drift tests, race, Chromium/Firefox/WebKit,
  both themes and 320-1920px/reflow, keyboard/focus and actual media inspection.

## Execution Boundary

A dedicated read/check and submit flow accepts only source job identity, request
identity and an encrypted confirmation. It never runs arbitrary supplied graphs.
Recorded resolved input is authoritative when available; legacy form values are
explicitly weaker evidence. The current ordinary builder, permission checks and
GPU dispatcher remain authoritative for execution. A current file observation
is not ComfyUI runtime-loaded-byte attestation.

The check compares saved/current manifest, definition, normalized submitted graph,
resolved parameters, component names/hashes and owned retained input materials.
Pending/unavailable checks cannot confirm. Definite missing components or inputs
show the reason and an editor route. When host inspection is explicitly disabled,
the dialog discloses unobserved bytes instead of claiming exact reproducibility.

Confirmation binds owner, request, immutable source evidence and current prepared
execution. Before enqueue and before GPU admission, compare again. Dispatch-time
drift fails the new job without sending; uncertain reads wait without owning GPU.
An encrypted typed repeat constraint travels with the ordinary job payload.

A durable repeat receipt and fully prepared ordinary job are created atomically.
Quota reservation/publication reuse existing idempotent operations; recovery can
finish an interrupted publication. Receipt identity survives source/job removal
and forbids replay of a removed result under the same request ID.

An unknown response is not absence. The browser durably records the identity
before POST and recovers by GET. Explicit abandonment writes a negative receipt
under the same owner lock as creation; a late confirmation cannot resurrect it.
If a child already exists, abandonment returns that child's receipt unchanged.

The dialog does not replace the studio draft. Opening the editor is a separate
explicit branch action, not a promise of an identical run. New repeats still
have a unique output prefix and retain source lineage and their own quota/job.
