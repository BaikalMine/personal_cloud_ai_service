# Generation Feedback And F13 Local Acceptance

Date: 2026-09-10. Scope: studio frontend ownership and recovery feedback.
Production, ComfyUI, GPU workloads, installed agents and the live database were
not changed. No schema or server API change is part of this stage.

## Implemented

- `generation-feedback.js` provides shared status text, semantic classes, busy
  controls, resource presentation and a bounded JSON request boundary. Existing
  disabled-state ownership and unchanged text nodes are preserved. Durable
  generation, assistant and draft transports retain their own protocols.
- Optional resource reads coalesce, retain known values through transient
  errors, distinguish empty/error/access states, and discard replies after
  pause or accepted evidence. Requests have a 20-second timeout and no automatic
  retries. Authentication redirects and 401/403 offer sign-in.
- Workflow capabilities, queue facts, gallery selection and preflight use these
  resource states. Failed queue reads invalidate estimates. Preflight rejects
  evidence for changed parameters. Page departure aborts optional reads; return
  never repeats a preflight POST. Closing the gallery fences its late response.
- Saved settings use the existing `generation-recipes.js` module for reads,
  selection and single explicit writes. Confirmed mutation responses update the
  list directly. Unknown responses require a list review before another write;
  reads cannot overlap a pending write. A late acknowledgement cannot clear a
  newly edited name. These are non-durable saved settings, not an exactly-once
  server mutation protocol.
- Draft, assistant, uploads, submission and results reuse the presentation
  helpers without transferring their domain state to the shared module.
- Required-module checks, script ordering, embedded asset registration and a
  Go ownership test cover the new boundary. No frontend framework was added.

## Defects Found And Corrected

- The capabilities callback used a removed function name. It now calls the
  existing video-profile synchronizer without resetting model defaults.
- A result-to-editor read interrupted by pagehide used to consume its URL and
  handled flag. It now retains the source until the resumed read completes.
- Reporting a failed remote draft choice overwrote the visible conflict state.
  The shared presentation now preserves the conflict and its recovery actions.
- Test fixes: queue actions require opening the native Queue And Limits
  disclosure, plus the results pane on narrow screens. The all-modes visual
  test now confirms draft saving before navigating to its second theme; WebKit
  otherwise reported a cancelled cross-document draft request as an access
  check error. Error assertions were kept, not filtered out.

## Verification

- Final Node suite: **371 passed**, including the new conflict-feedback test,
  resource lifecycle tests, saved-settings mutation tests and existing payload
  golden fixtures. A synthetic new model parameter still round-trips through
  launch, draft and saved values without another serialization allowlist.
- First Chromium subset: **24 passed**. First broad run: **307 passed, 15
  expected viewport skips, 14 failures** from the catalog callback, undisclosed
  queue controls and draft conflict presentation described above.
- Second broad Chromium run: **327 passed, 15 expected skips, 2 failures**.
  The two failures were mobile/tablet conflict presentation captured before its
  fix. Final targeted Chromium rerun: **8 passed**, covering that exact case and
  both-theme studio flows at 390, 768, 1440 and 1920 pixels.
- Firefox: initial **44 passed / 4 queue-fixture failures**; corrected feedback
  suite **40 passed**, final conflict checks **2 passed**. The initial studio
  cases passed and the final runtime change was confined to conflict feedback.
- WebKit: **46 passed / 2 visual-test navigation failures**; the feedback suite
  was green. Corrected studio rerun **8 passed**; final conflict **2 passed**.
- Final `go test -p 1 -count=1 -timeout 240s ./...` passed in a network-isolated
  container, with the real guard protocol fixture enabled. PostgreSQL-specific
  tests were skipped because no test database was connected; no new database
  integration acceptance is claimed. `go vet ./...` passed. Final Windows amd64,
  CGO-disabled build passed and was not executed or installed.
- Screenshot baselines were not updated. Existing payload screenshot assertions
  passed in the broad run. Inspected actual recipe error/sign-in mobile views in
  both themes and the final conflict view; messages/actions fit without covering
  the dock. New error-state axe checks reported no serious/critical violations.
- `git diff --check` passed. Failed-run traces and screenshots remain available.

Evidence directories under `artifacts/`: `f13-feedback-first`,
`f13-feedback-chromium`, `f13-feedback-final-chromium`,
`f13-feedback-firefox`, `f13-feedback-firefox-final`, `f13-feedback-webkit`,
`f13-feedback-webkit-studio-final`, `f13-feedback-conflict-final`,
`f13-feedback-conflict-firefox`, `f13-feedback-conflict-webkit`.

The previews serve JavaScript/CSS from the read-only source mount; templates
are compiled into the preview binary. The broad runs overlapped fixes, which is
why the exact corrected scenarios were rerun against final sources separately.
Do not describe either broad run as entirely green.

## F13 Acceptance

All named orchestration owners in F13 are now implemented and locally checked:
uploads, payload/draft, submission/recovery, assistant, results/history and
shared feedback. Their public boundaries have JSDoc; replaced page-local
transport/render/serialization owners were removed. Manifest constraints and
quality profiles remain authoritative inputs to the task-specific editor, while
the tested generic payload adapter discovers ordinary parameters by field name.
This satisfies the local maintainability gate without an arbitrary line-count
target or an automatically generated form wall.

Prior module evidence remains in the upload, payload/draft, submission,
assistant-session and results verification documents. F13 is **verified locally**,
not deployed. F14 release/version compatibility, F15 collections, D10 usability
and release acceptance, and earlier real-GPU/rollout requirements remain open.

Preview: `http://127.0.0.1:18119/preview/generate` in the detached container
`gateway-f13-feedback-final-preview-20260910`. Earlier previews were retained.
