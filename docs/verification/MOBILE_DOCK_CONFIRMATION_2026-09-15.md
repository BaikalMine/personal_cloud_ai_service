# Mobile Dock And Confirmation Verification

Status: deployed as v2026.09.15-ui.1 at 15:36 Moscow. Earlier sections record
the local verification and preparation sequence, not the current deployment state.

## Mobile Create Dock

The reported gap was reproduced at 390 x 844: the dock bottom was 756 px,
while the mobile navigation started at 779 px. The existing bottom declaration
had no effect on a statically positioned element.

The dock now uses fixed positioning below 900 px after layout measurement.
ResizeObserver measures navigation height (including safe-area padding), editor
width and dock height. The editor reserves space for the dock. Without this
enhancement the form retains its normal flow. The existing keyboard-open state
returns the dock to normal flow. Desktop positioning is unchanged by the rule.

Verified with tests/ui/studio-dock.spec.cjs:

- Chromium and WebKit: dock bottom 779 px, navigation top 779 px, zero gap.
- Firefox: the same zero-gap geometry.
- Viewport heights 667 and 932 px, expanded summary without field overlap,
  result/configure tab visibility, and simulated keyboard-open CSS state passed.
- Chromium screenshot inspected: the dock meets the navigation without overlap.
- Actual device keyboard behavior and production user acceptance remain open.

Evidence directories under artifacts/playwright:

- studio-dock-before (expected failing reproduction: 23 px).
- studio-dock-chromium-final and studio-dock-webkit (one scenario each).
- d02-mobile-firefox-completion (8 confirmation checks plus 4 repeats of the
  same mobile dock scenario; project labels do not represent desktop dock tests).

## Shared Confirmations

Local changes cover expired form approval after native validation failure,
cancel/accept and queued-close races, disconnected or disabled submitters,
single-action native confirm fallback, topmost nested focus traps, scrollable
long content with visible actions, and sidebar focus restoration on resize.

The final long-content accessibility checks include both themes and four
viewport projects, keyboard scrolling to the end, and an axe audit:

- confirmation-accessibility-chromium: 8 passed.
- d02-mobile-firefox-completion: 8 confirmation checks passed.
- d02-webkit-accessibility-completion: 8 passed.

Earlier complete shared-confirmation suites: 36 passed per browser in
shared-confirmation-chromium-final-v2, shared-confirmation-firefox-final-v2,
and shared-confirmation-webkit-final. Consumer suites in
confirmation-consumers-{chromium,firefox,webkit}-final each passed 29 checks
with one intentional duplicate-project skip. These earlier suites precede
the mobile dock change; they are not a complete post-dock regression run.

The full JavaScript unit suite after the dock change passed 450/450 tests.
Fixture submissions are intercepted; these tests do not perform production
mutations or prove real GPU-job execution. D02 and full-plan acceptance remain
open. No deployment, Docker cleanup, or storage compaction was performed as
part of this verification.

## Post-Dock Regression And Release Scope

The 1107-file first-release manifest was compared with the working tree again.
Only six recorded product files differ: app.js, dialog-focus.js,
generation-studio.js, shell.js, studio.css and style.css under
internal/gateway/static. Recorded backend and migration files match. This is
not an inventory of unlisted files and does not replace a frozen release manifest.
The live container remains 9b569ca49fa68ef67679d85ec456f11bfd5ab2d85b9fe8dcb692ab29682f0a3d,
using image a31415888f2b2fee798c8ad8dcd11d4574dfcf868700459309d965bb33a8a5a2,
healthy. No new candidate image has been built or deployed in this step.

Expanded Chromium suite: ui-release-studio-confirmations, 150 passed,
6 skipped, 8 failed. The eight failures were cover-loading tests: the Windows
fixture server returned HTTP 503 because thumbnail rendering requires /bin/sh
and ffmpeg. This run is not an all-green regression result.

A temporary Linux fixture served the same thumbnail as HTTP 200 image/png
(24626 bytes). Retrying with the Windows browser passed image loading but
failed eight screenshot comparisons (ui-release-linux-covers). Retrying in the
project's pinned Linux Playwright image passed all eight scenarios, including
unchanged screenshot baselines (ui-release-linux-browser-covers).

Together these runs cover 158 passing scenarios, with six skips, across mixed
environments; they are not a single complete Linux/browser matrix. No assertions
were weakened and no snapshot baselines changed. The temporary Linux fixture
container was stopped and auto-removed, as was the test runner. Existing Docker
images and build caches were reused; no new image or persistent volume was
created. Production services remained running and Gateway healthy.

Next release gate: freeze the six-file UI candidate against the installed
source, build and rehearse it, then use a Gateway-only rollout with current
state checks. Do not replay the first-release agent/migration script.

## Frozen Candidate Built At 15:27 Moscow

Completed the freeze and build gate after the preceding checks:

- Source: artifacts/production-release-20260915-ui1/source, exactly 1107
  original-manifest files, replacing only the six selected UI files.
- Preparation verified every original frozen file before copying and verified
  every copied file against its captured SHA-256. Unlisted working-tree files
  were not included in the Docker build context.
- Source manifest SHA-256:
  E96721D85D3AAFBE87E4FD45804C90542838B94F95437CA14806D40A3F63E11E.
- Tag: ai-gateway-ready:20260915-ui1; version: v2026.09.15-ui.1.
- Image ID: sha256:81a47abd10f012fd7d79a237308a140ed970d9192fee8839504a987f9b5efd55.
- Embedded version and contracts read using --version-json in a read-only,
  network-disabled disposable container. Metadata records modified=true and
  build time 2026-09-15T12:27:21Z. Receipt: build-result.json beside the source.
- Production image/container identity still matched the first release and
  health was healthy at 15:28 Moscow. No production restart occurred.

This creates one candidate image; preserve it and the installed rollback image.
Remaining before activation: isolated startup rehearsal against a database copy,
candidate asset verification, current idle-state checks and Gateway-only rollout.
The version metadata check is not a startup, database or authenticated smoke test.

## Production Activation

Fresh online schema-94 dump restored successfully in a network-disabled,
temporary PostgreSQL with memory-backed storage: schema 94, seven users.
Candidate startup in that same isolated network namespace passed healthz,
readyz and login checks; all six served assets matched the frozen manifest.
Both rehearsal containers were removed. No authenticated candidate smoke was
performed in this second-release rehearsal.

Production activation completed at 2026-09-15T15:36:22+03:00 after two idle checks,
including one with Gateway stopped. The first preflight attempt stopped before
production changes due to scalar-output indexing in PowerShell; this was fixed
before the successful deployment. No failed activation occurred.

Installed container: 1b5482ab00b5adfa32ba2cb14fb20aa4a4cb4d822b394dd4255d9e0140f50f61.
Image: sha256:81a47abd10f012fd7d79a237308a140ed970d9192fee8839504a987f9b5efd55.
Embedded version confirmed as v2026.09.15-ui.1. Production HTTP SHA-256 matches
all six selected assets. Gateway healthy; healthz, readyz, both login listeners
and ComfyUI returned 200. Only Gateway was recreated. No database rollback or
agent restart occurred. The previous image and Compose backup remain available.
Receipts: deployment-result.json and production-assets.json in
artifacts/production-release-20260915-ui1. Real-device/user acceptance remains open.
