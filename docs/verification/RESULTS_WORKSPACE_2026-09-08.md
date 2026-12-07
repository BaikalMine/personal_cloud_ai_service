# Results Workspace: Local Verification

Scope: D05 in `frontend/REDESIGN_2026-09-05.md`, the F09 result inspector,
and transfer of a retained result to the F02 dataset editor. This is an
implementation in Gateway, not a separate mockup. The overall roadmap remains
open. Design decisions are in `RESULTS_WORKSPACE_DESIGN_2026-09-07.md`.

## Implemented Contracts

| Requirement | Implementation and evidence |
| --- | --- |
| Compact Results library | `gallery.html` and `gallery.css`: real image/video tiles, short identity/time, favorite star, Use action and touch-accessible menu. Search/type are primary; dates/flags are disclosed; active filters can be reset. Collections move above the grid on tablet/mobile. |
| Preserve organization and selection | `gallery.js` retains collection/tag/pin/favorite/hide/export endpoints. Owner-scoped filters, selected media IDs and scroll survive navigation. Metadata saves capture the original card and cannot overwrite a later open editor. |
| Full media viewing | `gallery-viewer.js` and `gallery-viewport.js`: fit, actual pixels, zoom, pan, neighbors, separate mobile media/facts views, native dialogs with focus return. No image inversion, cropping or backdrop decoration substitutes for the actual media. |
| Result inspector | Submitted prompt/model/seed/options/LoRA/processing, recorded source links and retention are separate from measured dimensions/file facts. Original JSON is downloadable without rewriting large integer seeds. Missing historical evidence is explicit; only the selected output is measured. |
| A/B | Shared scale and normalized view center for images; common play/pause/seek and drift correction for two videos. Sensitive items require reveal, errors stop comparison playback, close releases sources. The inspector and comparison never submit GPU jobs. |
| Compatible destinations | `generation_gallery_destinations.go` derives options from current recipe, model and user policies. Exact model IDs travel to the editor. Reference-only video models cannot accept first/last frames. Invalid slots and late source reads do not replace a different current input. |
| Exact retained image | `UserGenerationMediaByID` checks owner, service, kind, visibility and both expiry boundaries. A result outside the latest 100 is still addressable; the response's string identity preserves IDs beyond JavaScript's exact integer range. |
| Dataset reuse | Migration 79 and `gallery_dataset_import.go` persist owner/request receipts. Import creates or appends atomically with dataset revision and quota checks, preserves captions/settings/exclusions, deduplicates the same asset and never starts training. Lost acknowledgement uses GET recovery, not automatic repeat POST; explicit abandonment fences a late request. Receipts survive source/dataset deletion. |
| Frontend ownership | Replaced gallery selectors and old viewer/compare handlers were removed from `style.css`/`gallery.js`. State, viewport, inspector and destination logic have separate owners. Colors remain shared theme tokens; gallery utility text is at least 12 px. |

## Server And JavaScript Checks

- Full uncached `go test -p 1 -count=1 ./...` passed with a separate PostgreSQL
  16 instance on tmpfs. Packages run serially because integration fixtures reset
  their schema. Final run included `TestGalleryExactLookupIntegration`.
- `go vet ./...` passed. Targeted `go test -race -count=1 ./internal/gateway
  -run 'TestGallery(ExactLookupIntegration|DatasetImportIntegration|CompatibleDestinations|DestinationPresets)'`
  passed against the same isolated database.
- The exact lookup test checks a 101-newer-results boundary, ID
  `9007199254740993`, malformed/duplicate query parameters, another owner,
  hidden/expired media, expired parent events, wrong media type and service.
- Import tests cover retained manual fields, revision conflict, duplicate asset,
  changed request identity, foreign ownership, six concurrent identical sends,
  discard before/after acceptance, source/dataset deletion, revoked training
  permission and absence of generation/GPU work.
- All 178 Node tests passed, including selected-output evidence validation,
  stale read cancellation, geometry, exact seed handling and palette/type gates.
- `git diff --check` passed; existing LF/CRLF warnings were not addressed by
  unrelated bulk rewrites.

## Browser Evidence

Preview: `http://127.0.0.1:18095/preview/gallery`, container
`gateway-results-preview-20260908`. It uses real local JPG/MP4 fixtures with
synthetic preview passports, not real generated quality claims.

- `tests/ui/gallery-workspace.spec.cjs` covers both themes and 390/768/1440/1920,
  plus 320 px and 640x450 geometry equivalent to 200% reflow at 1280x900.
  Reflow is not a claim that OS/browser zoom was exercised on physical devices.
- The suite includes axe on the library and inspector, focus return, keyboard
  tabs, contained full images, raw JSON seed, image and video A/B, exact model
  and slot selection, denied source roles, expired output, failed/read retry,
  new/existing dataset, duplicate import, lost response, unknown GET, discard,
  denied session storage and absence of `crypto.randomUUID` on HTTP/IP.
- Firefox final: 66 passed, 6 declared viewport-only duplicates skipped,
  0 failed. Artifacts: `artifacts/results-firefox-acceptance`.
- WebKit final: 66 passed, 6 declared viewport-only duplicates skipped,
  0 failed. Artifacts: `artifacts/results-webkit-acceptance`.
- Chromium combined final run: 73 passed, 15 declared viewport-only duplicate
  skips, 0 failed. It includes all expanded Results scenarios, legacy gallery
  compatibility, state/axe checks and four unchanged new baselines.
  Artifacts: `artifacts/results-chromium-release-check`.
- Neighboring editor/repeat/dataset/LoRA regression: 76 passed, 10 declared
  duplicate skips, no failures. Artifacts: `artifacts/results-editor-regression`.
- Four canonical Linux `gallery.png` baselines were visually inspected before
  replacement. Other page baselines were not updated. New comparisons load
  permitted offscreen media before a full-page screenshot without revealing
  sensitive media. Artifacts: `results-snapshot-review`, `results-snapshot-update`.

## Defects Found During Acceptance

Fixed: a mis-specified test asking for Krea2 slot 3; HTTP/IP import ID creation;
Latin `n` incorrectly splitting tags; unreadable sensitive-cover text in light
theme; oversize mobile dialog header; keyboard-inaccessible scrolling JSON;
one-column tablet contact sheet; and a video icon collapsed by shared button CSS.

Firefox exposed an unnecessary seek to the already-selected time followed by
a `waiting` event while both streams were fully buffered. Playback now avoids
that seek, checks actual buffer readiness and fences late play promises.
Playback errors are shown inside the active dialog. No codec assertion was
skipped to make this check pass.

Two broader existing screenshot mismatches remain outside D05: mobile studio
and tablet profile. A run against the older
`gateway-generation-repeat-preview-20260907` produced exactly the same PNGs
as the current preview. SHA-256 pairs:

- mobile `generation-step-1-actual.png`:
  `1BA7A7C18931A85EEA24F11769858577670D6C53230DF97AB90A76C36E2D7FA5`
- tablet `profile-actual.png`:
  `8F6B54291DC6673115257DE2CE7F3D68D67511A9E01211704813DD7D61CFC3B9`

The previous binary comparison shares the current mounted static files; it
proves unchanged non-gallery rendering between these binaries, not a historical
production rendering. D05 CSS changes remove gallery-owned selectors and load
the new stylesheet only for Results. Diff images identify earlier notification
copy/count and studio action differences. The two broad snapshot tests remain
red, not waived or relabeled green; subsequent pages in their loops are not
covered by those aborted tests. Desktop/wide loops passed all ten surfaces.
Artifacts: `results-shared-style-regression`, `results-previous-preview-comparison`.

## Remaining Work

- General D10 acceptance still includes the existing screenshot drift, full
  user/permission matrix, real-device zoom and release smoke.
- F09 independent postprocessing, its workload/limit enforcement and real GPU
  validation are not implemented by this inspector or by browser A/B playback.
- F06 real assistant quality and F08 real LoRA quality remain separate gates.
- No production update, ComfyUI interruption, real GPU execution or mining
  change occurred. Rollout and the rest of F01-F15/D01-D10 remain open according
  to `IMPLEMENTATION_PROGRESS_2026-09-05.md`.

## Final Run And Cleanup

The combined Chromium run finished successfully without snapshot updates. No
required test process remained running. The final formatting check for the new
Go files produced no filenames.

Only `gateway-results-db-20260908` remained attached to the isolated database
network at cleanup. That tmpfs container and
`gateway-results-test-net-20260908` were removed successfully. The local preview
was retained and returned HTTP 200 after cleanup. Production containers, prior
previews, user data and the actual ComfyUI/GPU processes were not changed.
