# F09 Typed Postprocessing Views

## Scope

Verified locally on 2026-09-08. The common postprocessing dispatcher now creates
a dedicated encrypted library projection. Gallery, studio history, task list/detail
and execution passport distinguish it from sampler generation. This does not
enable HTTP confirmation, publication or the Improve Result action.

## Data And Lifecycle

- `generation_postprocess_view.go` projects exact source job/media IDs, decoded
  source measurements and requested processing plan. Decimal source IDs remain
  JSON strings. Stored views have a distinct version/purpose and authenticated
  encryption bound to owner and prompt ID, not a generic generation recipe.
- Job views decode the accepted owner-scoped receipt. Variant reads validate the
  stored purpose, owner, prompt, job when still present, media type and plan.
  Current source links are resolved again through the existing owner/access gate;
  hidden, changed or missing sources are unavailable, never replaced by a newer file.
- The shared submission/recovery projection inserts one typed library variant.
  Migration 82 changes the library variant's job FK from CASCADE to SET NULL.
  Deleting a job therefore preserves its independently retained projection for
  both ordinary and postprocessed results. Owner deletion still cascades private
  data; existing history/retention cleanup remains responsible for variants.
- Top-level postprocess job/variant/passport JSON omits seed. Ordinary numeric
  job/variant seed, including zero, and exact passport seed strings are preserved.
  Postprocessing is blocked from ordinary repeat/retry/edit-parameters actions.
- Deleting the child leaves the variant's original source plan readable while
  its live job link becomes empty. A retained plan download is explicitly marked
  `retained_plan_only`, not presented as a recovered execution snapshot.

## Presentation

The existing compact results library, full-media viewer, task inspector and
studio history remain the UI foundation. No new framework, palette or layout
system was introduced. File/state are primary; source and plan are secondary.

Postprocessed entries show planned dimensions, optional upscale/color/interpolation
and rational target FPS, without invented prompt/model/seed fields. Measured
completed-file metadata remains separate. Dimensions and average-FPS disagreement
are announced. The measurement API's rational string FPS contract is parsed as
such, not mistaken for a numeric JSON field. Average FPS is not proof of CFR.

The inspector accepts purpose-matching postprocess passports without weakening
the ordinary seed check. Missing/unavailable source links are inactive. Opening
history or following a legacy variant URL does not execute anything or replace
the manual generation prompt. Existing download, comparison, compatible reuse,
sensitive-media reveal and keyboard/focus behavior remain in place.

## Verification

- Full uncached Go/PostgreSQL suite passed in read-only source containers:
  gateway 68.996s, database 20.570s, store 20.994s; all other packages passed.
- Targeted race tests passed for postprocess gateway/store and retention migration
  (25.530s/13.295s/5.233s). After adding real HTTP passport assertions, final
  gateway Postprocess race tests passed again (26.367s).
- The dispatch integration checks both normal and lost-response recovery,
  one library projection, real retained PNG media, mixed ordinary zero-seed
  history, task actions, hidden parent, deleted child and HTTP passport fields.
- Migration tests apply 81 -> 82 twice, retain old cipher/state/zero seed after
  child deletion and verify owner deletion still removes the private variant.
- All 183 JavaScript unit tests passed. `go vet ./...` and read-only gofmt checks
  passed; the last HTTP-test edit was also checked with gofmt.
- `postprocess-views.spec.cjs`: Chromium 29 passed / 3 intentionally skipped
  (390, 768, 1440, 1920 plus a mobile-only 320 check); Firefox and WebKit each
  15 passed / 1 intentionally skipped (390, 1440 plus 320).
- Ordinary regression: gallery-workspace, generation-repeat and tasks on Chromium
  390/1440, 77 passed / 3 viewport-specific skips. Includes sensitive reveal,
  exact large seed, shared image/video comparison, dataset transfer, lost response,
  task cancellation, access revocation and keyboard/reflow behavior.
- Rendered screenshots inspected for desktop/light, mobile/dark, 320px rational
  FPS, task source details and the actual postprocess history card. No overlapping
  controls or viewport overflow observed. New light/dark viewer Axe checks passed.

Artifacts: `artifacts/postprocess-views-{chromium,firefox,webkit,regression}`.
Preview: `http://127.0.0.1:18096/preview/gallery-postprocess`, container
`gateway-f09-view-preview-20260908`, dedicated network `gateway-f09-view-ui-20260908`.
Preview sources/plans are presentation fixtures; displayed dimensions/FPS are
measured from existing real JPEG/video files, not outputs of a GPU postprocess run.

## Boundaries And Cleanup

Production, its database, ComfyUI, GPU/mining and existing previews were untouched.
Migration 82 has only been applied in the temporary test database, not production.
Temporary `gateway-f09-view-db-20260908` and `gateway-f09-view-tests-20260908`
were removed after all tests completed; the UI preview stays available.

F09 remains open: explicit HTTP confirm/recovery/publication, Improve Result UI,
unknown upload reconciliation, controlled real GPU/audio/output acceptance,
full permission/product matrix and coordinated release are still required.
