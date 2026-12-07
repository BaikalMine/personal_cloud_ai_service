# Generation Results And History Modules

Date: 2026-09-10. Scope: the results/history portion of F13, verified locally.
This is not production rollout or completion of F13/D10.

## Ownership

`generation-results.js` owns the DOM presentation of retained outputs, one shared
job card for standalone and batch entries, batch summaries, comparison, history
filters, disclosure state and expiry labels. The existing
`generation-lightbox.js` remains the playback, download and focus-trap owner.
Lucide icons and shared controls/status tokens are reused without new CSS.

`generation-history.js` extends the existing history reducer with projection,
transport and controller boundaries. It owns jobs/batches/variants reads, older
linked-job hydration, timelines, list cancellation, winner selection, branching
and the shared live-event/poll lifecycle. Existing named job/batch/history slices
and batch selection/difference helpers remain the state model.

`generate.js` supplies editor adaptation, submission handoff and presentation
callbacks. It no longer contains separate standalone/batch card builders, list
fetchers, history preference persistence, comparison builders or fallback video
handlers. The obsolete `my-results` gallery builder was removed after confirming
that no current template creates that root; the actual gallery page is unchanged.
The page is approximately 1,019 lines shorter than at the start of this stage.

## Preserved Contracts

- Existing authenticated HTTP routes, form-encoded mutation fields, current CSRF,
  same-origin credentials, bounded reads and no automatic mutation retry.
- Active single-launch cancellation remains with the submission controller.
  A confirmed batch is accepted into the history view without another POST.
- Batch completion/error/cancellation/missing counts, progress and ETA; two-item
  comparison, parameter differences, winner and branch actions.
- LoRA verification opens its existing comparison; postprocess entries never
  enter ordinary generation repeat or batch-branch parameter editing.
- Retained images/videos, sensitive reveal, download and the existing viewer.
  Expiry is presentation only and never initiates file deletion.
- The history-collapse localStorage key, filters and requested-job links.

## Races And Recovery

Reads coalesce; old replies cannot repopulate a suspended, resumed or revoked
history. A mutation acknowledgement or confirmed batch handoff invalidates an
older list request even when transport ignores abort. A failed read retains
known cards, filter/selection state and a reachable retry action. A failed
timeline has its own retry; no task is submitted by either action.

401/403 or a redirected response clears history, variants, retained output and
open viewers, stops the optional reads and shows sign-in. A linked older task is
hydrated from detail before revealing it; transport failure is not described as
confirmed deletion. Branch preparation rechecks the editor values and actual
file identities, so a late response cannot replace changed text or material.

Keyed cards preserve unchanged media DOM. Replacement cards preserve expanded
details and restore the matching action's keyboard focus. Batch-header changes
can move an unchanged card; focus restoration checks the actual active element,
not merely whether the old node remains connected.

Page departure stops reads and closes viewers. Preview playback additionally
checks the view's active visibility before reacting to hover/focus. This is
necessary because closing a viewer can uncover a hovered preview after pause.
Resuming the page does not replay cancellation, winner selection or branching.

## Verification

All data, media and HTTP fixtures are synthetic/local. No production config,
database, installed agent, ComfyUI process, mining or GPU job was changed.

- Node: 356 tests passed, including 24 history-controller cases and results/
  playback helper coverage. No network required.
- Broad Chromium regression: 307 passed, three expected viewport skips and six
  failures. Two failures exposed late hover playback on page departure; four
  came from the older postprocess fixture returning a job instead of the real
  `{job, transitions}` detail response. Both causes were corrected.
- Corrected results/postprocess suite on all four viewports: 117 passed, three
  expected skips. Results cases run in both light and dark themes and cover
  batch actions, stale editor replies, auth loss, partial reads, old links,
  timeline retry, actual decoded/playing video and sensitive-image reveal.
- Addressed final media/postprocess cases on mobile/desktop: six passed.
- Axe serious/critical checks and viewport-overflow assertions pass in the
  addressed error/result/comparison workflows. Screenshots were inspected with
  real raster media, not only placeholder geometry.
- Eight batch-group/workbench baselines changed for action icons. Four comparison
  baselines stayed unchanged. The four viewport scenarios then passed without
  updating snapshots (18.4 s).
- Full Go test run without PostgreSQL passed. PostgreSQL-dependent cases therefore
  skip; this stage makes no new DB acceptance claim. Full vet and Windows amd64
  CGO-disabled build passed. Cross-built programs were not installed or executed.
- Final Firefox and WebKit: 44 passed each on mobile/desktop in both themes,
  including real video decode/playback and pending-action/focus tests.
- Post-visual Go registration/template checks passed (Gateway 1.326 s). Final
  results/studio Chromium regression: 104 passed on all four viewports (3.0 min),
  after the final icon and error-style adjustments. `git diff --check` passed.

Artifacts: `artifacts/f13-results-final`,
`artifacts/f13-results-accepted-chromium`, `artifacts/f13-results-media-final`,
`artifacts/f13-results-snapshots-updated`, `artifacts/f13-results-snapshots-verified`,
`artifacts/f13-results-firefox`, `artifacts/f13-results-webkit`,
`artifacts/f13-results-studio-final`. Earlier failed-run artifacts remain as
evidence rather than being removed or relabelled as passing. All verification
sessions finished; only detached local preview services remain running.

## Remaining Work

The shared loading/error presentation and remaining page bindings in F13 remain
open. F14/F15, D10, real-GPU/quality acceptance and controlled rollout are separate
work. This frontend extraction neither proves those criteria nor changes live
service configuration.

Final preview: `http://127.0.0.1:18117/preview/generate` (local fixtures only).
