# LoRA Library and Passport UI

Status: implemented and locally verified for the scope below. F08/D07 remain
open. No production deployment or real GPU job was performed.

The subsequent [compatibility and Use stage](LORA_USE_2026-09-07.md) extends this
card. The scope and results below describe the preceding library-only stage.

## Implemented

`GET /train-lora` now opens My LoRA / Datasets instead of putting an empty
training form before existing work. Explicit dataset/version links retain the
working editor. `new=1` opens an empty unsaved set without loading the latest
saved dataset or creating a database record. Legacy form validation retains its
submitted editor; successful create/cancel redirects select the affected LoRA,
and delete clears stale selection. Existing form feedback remains visible.

The LoRA list uses the existing owner-scoped task API, literal search, state
filters and 30-row cursor pagination. A changed revision reconciles the first
page instead of mixing versions. The Datasets view uses the existing capped
20-set API, shows frame count, size and expiry and opens the exact selected ID.
Session preferences contain filters and selected ID only, keyed by owner.

The inspector reads task detail and passport only when selected. It shows the
trigger, family/base, file facts, recorded source-version link and task link.
Download is offered only for the exact task-owned download path. Source snapshots
use passport availability, which checks the recorded hash; there is no fallback
to a newer working set. Requested and executed settings are separate, historical
63-bit seeds remain strings, and the full component/archive/adapter/tuner hashes
are in a disclosure. Missing legacy evidence is explicitly labelled.

Shared task thumbnails are labelled as source dataset frames. Hidden sensitive,
expired and nonlocal URLs are not fetched; source expiry removes the image
without losing row focus. Backgrounding removes thumbnails and disables detail
actions; returning refreshes both reads. Request epochs reject stale selection
replies. Access loss clears list, detail and outstanding reads. Network/read
failures offer retry without making a mutation.

The surface reuses the shared theme, controls, task rows and status model.
Desktop detail is an unframed inspector with available-height calculation;
mobile uses a native full-screen modal with Back and Escape. The scrollable
body cannot push the action footer out of the viewport. New JS/CSS are included
in production asset routes and version hashing.

## Verification

- Go: `go test -count=1 ./internal/gateway ./cmd/ui-preview
  ./internal/loratraining ./internal/trainingagent` passed in the isolated
  Go/FFmpeg image. This run had no test database; existing database-backed
  passport/API acceptance is recorded in the preceding server report.
- Shared adapter path tests passed, including namespace/family distinctions and
  synthetic worker installation. `ArtifactRelativeName` preserves the historical
  worker layout; this helper does not itself establish ownership or availability.
- Chromium: all 40 library cases passed across 390, 768, 1440 and 1920px,
  including both themes, 320px long text, exact source/download/task URLs,
  requested seed fidelity, no launch on open, legacy/read-error/revoked states,
  stale replies, cursor revision reconciliation, new-set behavior and thumbnail
  privacy/expiry. Serious/critical axe findings: none in the tested library/detail
  views. Footer containment is asserted separately from horizontal overflow.
- Dataset and caption-panel regressions on mobile/desktop: 25 passed, 9
  intentionally skipped by their existing viewport guards. Combined run with
  20 library cases: 45 passed, 9 skipped.
- Firefox desktop: all 10 library cases passed in the existing Playwright image.
  The initial native attempt could not start because Windows had no matching
  Firefox binary; no product assertions ran in that failed environment attempt.
- WebKit mobile: all 10 library cases passed in the same isolated test setup.
- Screenshots inspected: desktop library and passport in light/dark, mobile
  passport in light, and narrow long-name containment via the browser gate.

Evidence: `artifacts/playwright-lora-library-final/`,
`artifacts/playwright-lora-library-final-wide/`,
`artifacts/lora-library-firefox/`, `artifacts/lora-library-webkit/`.
Browser data are synthetic fixtures, not proof
of actual LoRA quality or real GPU execution.

Local preview: http://127.0.0.1:18090/preview/lora-library, container
`gateway-lora-library-preview-20260907`, read-only workspace mount, no production
database or model/GPU mounts. The older preview instances were not modified.

## Remaining F08/D07

Exact current adapter identity and architecture compatibility, Use handoff to
generation, persisted explicit A/B series and full-image comparisons, verification
result covers, Train Again from the recorded snapshot and the four-step training
editor remain unfinished. The next implementation boundary is the typed generation
source handoff described in `LORA_LIBRARY_DESIGN_2026-09-07.md`, not an implicit
generation request from this read-only library.
