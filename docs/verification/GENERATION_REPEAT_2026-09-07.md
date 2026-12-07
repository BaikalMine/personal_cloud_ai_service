# Checked Generation Repeat

Date: 2026-09-07. Status: implemented and verified locally.
Scope: the checked-repeat part of F09 and its entry from the D05 viewer. This is
not full F09/D05 acceptance, standalone postprocessing, or production rollout.
Product decisions: `GENERATION_REPEAT_DESIGN_2026-09-07.md`.

## User Path

Repeat in generation history opens a separate native dialog; it never replaces
the studio draft or calls its submit handler. The gallery video action and image
viewer open the same dialog. Sources without a durable job keep the existing
explicit parameter-editor link instead of pretending to offer checked repeat.

The dialog shows original retained image/video outputs, the current model and
workflow, an exact decimal-string seed, prompt, input availability, relevant
image/video quota, human before/after changes, and expandable technical evidence.
Unknown quota is not called unlimited. Missing historical file hashes are not
called file replacement. Rejected or unconfirmed original sends are disclosed;
recorded parameters do not prove that the original execution completed.

Confirm creates one ordinary queued job. Edit copy is a separate explicit route
using the existing protected job-source editor flow. The dialog supports both
themes, scrollable facts, fixed actions, a shared keyboard focus trap and focus
restoration after history rerender. Source media uses contain-fit images/native
video; close/hidden, expiry and output switching release media. Sensitive bytes
are not fetched before explicit reveal, including in this new dialog.

## Execution And Recovery

Migration 77 creates `generation_repeats`. Creation holds the owner lock and
atomically stores a receipt, a fully prepared ordinary job, its request identity
and transition. Publication and quota reservation use existing idempotent store
operations. Status recovery finishes interrupted publication without creating
another job. The receipt survives deletion of source/child jobs; deleting its
owner cascades. Migration from 76 preserves execution evidence without backfill.

The check/submit/status/discard routes are owner-scoped, current-access checked
and no-store. POSTs require CSRF and accept only bounded source/request identity
and, for submit, an encrypted confirmation. Confirmation binds purpose, owner,
request, source evidence, current prepared input/graph/definition/manifest, file
observations and retained input identity, with a five-minute expiry.

Conditions are rechecked before atomic creation and again by the common
dispatcher before GPU admission. File or graph drift does not send a new prompt;
uncertain reads wait without occupying GPU. The execution passport retains the
confirmation and source public ID even after source deletion. Client-supplied
graphs or arbitrary typed execution inputs are not accepted.

Before POST, the browser writes and reads back an owner-keyed sessionStorage
pointer. Failure prevents sending. Unknown responses survive close/reload and
recover by GET; there is no automatic POST replay. A 404 is still uncertain.
Explicit recheck uses the same request ID, and explicit abandonment uses a
server-side tombstone serialized with creation. A late submit cannot bypass the
tombstone. If creation already won, abandonment reports the actual accepted job
instead of claiming to cancel it. Ordinary task cancellation remains separate.

## Verified

- Full uncached Go suite with isolated PostgreSQL: `go test -p 1 -count=1 ./...`.
- Final `go vet ./...` and `git diff --check` passed.
- Targeted PostgreSQL race detector passed:
  `go test -race ./internal/gateway -run 'GenerationRepeat|GenerationDispatch' -count=1`.
- All 167 JavaScript tests passed, including 12 pure repeat-controller cases.
- Chromium: 44 repeat cases at 390/768/1440/1920px, including 320px reflow,
  dark/light screenshots, keyboard, axe, native video and recovery.
- Firefox: 22 repeat cases at 390/1440px in the existing Linux Playwright image.
  A Windows attempt could not launch because that browser executable was absent;
  it is not counted as browser verification.
- WebKit: 22 repeat cases at 390/1440px passed in the Linux Playwright image.
- Final Chromium editor/LoRA regression: 60 passed at four standard widths.
- Existing gallery, batch screenshot and keyboard regression in the canonical
  Linux Chromium environment: 7 passed, 9 existing intentional skips, 0 failures.
  Windows screenshot comparison differed; Linux baselines were not replaced.

The editor regression exposed an adjacent pre-existing LoRA-panel defect: its
hidden seed input still participated in ordinary form validation and rejected
the ordinary random seed (-1). Inactive comparison controls are now disabled
without altering their saved values or hidden source identity. The added test
proves that entering/exiting A/B toggles native validation correctly; the full
LoRA verification flow and source-draft explicit launch passed afterward.

Database/API tests cover migration preservation, CSRF/ownership/access loss,
concurrent confirmations and discard fences, exact graph/seed/lineage, source
and child deletion, interrupted publication, expired confirmation, observed file
replacement at check/submit/dispatch, unavailable/expired/foreign input files,
legacy evidence and no automatic network sends. Fixtures use a fake ComfyUI and
temporary model files, not real inference. Browser routes use explicit fixtures.

Reports: `artifacts/generation-repeat-chromium-final`,
`artifacts/generation-repeat-firefox-container`, `artifacts/generation-repeat-webkit`,
`artifacts/generation-repeat-editor-regression-final`, and
`artifacts/generation-repeat-gallery-container`. Final disclosure/icon polish is
included in WebKit and the 8 passing repeat cases from the earlier combined
`generation-repeat-editor-regression` run. That run's 4 ordinary-launch failures
led to the LoRA fix above; they are not relabelled as passes. Inspected images
include desktop/mobile themes, expanded 320px technical changes and moving video.

## Limits And Environment

This is compatibility checking, not a guarantee of identical pixels. Host file
observations are not attestation of cached bytes loaded by ComfyUI. Input checks
bind retained owner/path/ID/size and probe availability; they do not freshly hash
the upstream input file bytes. These limits are disclosed, not inferred away.

No production, ComfyUI, mining or GPU process was modified. The temporary
`gateway-repeat-db-20260907` container and `gateway-repeat-test-net-20260907`
network were removed after Go and race checks. The separate fixture preview is
retained at `http://127.0.0.1:18094/preview/generate` (container
`gateway-generation-repeat-preview-20260907`). Existing previews were preserved.

Still required by the full roadmap: standalone allowlisted postprocessing with
own limits/queue/lineage and measured output, a complete result passport/inspector,
the D05 library redesign and synchronized A/B, runtime/GPU acceptance and rollout.
