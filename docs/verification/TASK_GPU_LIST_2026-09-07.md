# GPU Snapshots in Task Rows

Status: implemented and locally verified. Local fixture and
isolated-database evidence only. Not production rollout or full F07/D06 acceptance.

## Read Model

`GET /api/tasks/gpu-snapshots?task=kind:id` accepts up to 32 explicit identities
in repeated `task` parameters. It rejects duplicate identities, extra query keys,
aggregate kinds, empty or overlong IDs and characters outside ASCII letters,
digits, underscore and hyphen. Identity length is at most 200 bytes. The endpoint
authenticates with the existing session lookup and returns private/no-store JSON,
including its own 401 and 403 errors instead of redirecting to the login page.

The response has a common `snapshot_at` and one entry per requested identity,
in request order. Each entry contains `kind`, `id`, `available` and nullable `gpu`.
Unavailable, foreign and permission-inaccessible sources all return
`available: false, gpu: null`. An accessible source without an active coordinator
intent has `available: true, gpu: null`. Admin status does not bypass ownership.

One SQL statement resolves paired identity arrays, owner/permission-scoped
sources, current caption attempts, distinct GPU resources and eligible queue
ranks partitioned by resource. The single-inspector store method delegates to
this implementation. Existing priority head start, account eligibility, ready
intent, lease expiry, cancellation and reason precedence remain unchanged.

The read never renews readiness, advances a lease, probes an executor, decrypts
source payloads or dispatches work. It returns no foreign queue identifiers,
executor tokens, payloads or raw coordinator rows. Terminal source state does
not erase a still-held or unconfirmed reservation.

## Browser Behavior

The existing `task-gpu.js` asset now owns a separate list monitor alongside the
unchanged selected-inspector interface. No new asset, framework or registry entry
is required. Intersection notifications, scroll, resize, source reconciliation
and package disclosure reconcile visible rows with a 100ms debounce. The monitor
retains at most 32 visible source identities, not historical row samples.

One poll every five seconds runs independently of the owner's task revision.
The set has one expiry scheduler; evidence expires ten seconds after monotonic
request start, never response receipt or server wall time. Full response identity,
uniqueness, availability and common timestamps are validated before accepting any
entry. A malformed entry invalidates the whole requested sample.

Pause, disconnection, failed reads, expiry and viewport departure remove position
claims. Late replies cannot update a changed set. Failed reads back off to 30s;
manual refresh can immediately recheck visible sources, including previously
unavailable ones. Missing sources trigger list revalidation without repeated
revalidation loops. Active null intents keep polling; terminal null intents stop
until a new lifecycle, resume or explicit refresh requires fresh evidence.

The mobile inspector pauses list reads, while desktop may retain one list batch
and one selected detail monitor. Series aggregates and closed package children
do not receive fabricated queue positions. This is bounded polling, not the F12
shared live hub or a multi-tab load acceptance claim.

Rows retain their source state, order, selection, media nodes and action buttons.
GPU-only updates touch a compact reason, optional verified rank, check time and
the matching accessible row name. No per-row live regions, progress percentage,
ETA or extra interactive controls are added. A GPU-only outage does not disable
valid source cancellation. Existing shared typography/theme roles and 44px row
actions remain in use.

## Verification

- Full `go test -p 1 ./... -count=1 -timeout=300s`: passed on PostgreSQL 16 Alpine
  with no network/published ports, tmpfs data and no GPU devices. The test runner
  joined only that container's network namespace and used offline Go caches and
  read-only source mounts. The temporary database was removed afterwards.
- `go vet ./...`: passed. Full JS suite: 153 tests passed.
- Existing store reason/lease/priority/caption-attempt integration tests pass
  through the common batch implementation. Additional tests cover mixed sources,
  independent resource ranks, owner/permission separation, null/missing sources,
  common timestamps, 32-item boundary and invalid batches, unchanged source
  revisions during another owner's queue movement and terminal-but-held work.
  A complete before/after coordinator serialization verifies mutation-free reads.
- API tests cover validation, private envelope, source permissions, common time,
  no source payload/token fields and queue movement independent of task revision.
  A subsequent focused Go run also verifies the public route's JSON 401/no-store
  behavior, production static assets and template parsing.
- Thirteen list-monitor unit tests cover response integrity, capped sets, timer
  count, overlap, viewport changes, late replies, slow/future-clock evidence,
  retry/backoff, pause/disconnect, terminal release, unavailable revalidation,
  explicit refresh and global access loss. Existing inspector tests also pass.
- Initial focused Chromium run: 18 passed, 1 skipped, 1 test-focus failure.
  The failed assertion mixed GPU updates with the browser's asynchronous scroll
  from `focus()`. Using `focus({preventScroll:true})` isolates background behavior;
  exact row identity, height, top, scroll position and focus then pass.
- Initial screenshots inspected: desktop light and 320px dark rows. No overlap;
  the row state, reason, rank, timestamp and independent action remain readable.
- Broad Chromium regression: 227 passed, 69 matrix skips, 4 failures from the
  pre-existing series counter described below. All four failures are the same
  old assertion on different viewports, not four different source regressions.
- Final Chromium: 113 passed, 47 intentional matrix skips, zero failures.
  This run covers the final list and selected GPU monitors, corrected series
  regression, saved-parameter editing and studio modes at 390/768/1440/1920px,
  plus the dedicated 320px row/cancellation case in both themes.
- Firefox: 56 passed, 2 matrix skips, zero failures. This includes both GPU
  monitors, saved-parameter editing, phone/desktop and the 320px row case.
- WebKit: 56 passed, 2 matrix skips, zero failures on the same final scenarios.
- Final screenshots inspected: Chromium 320px light and 1920px dark, Firefox
  320px dark, WebKit 390px light. Earlier 768px dark and 390px light snapshots
  were also inspected. No row/action overlap observed; new layout checks have
  no serious or critical axe violations in any of the three engines.
- `git diff --check` passed for tracked changes, with only existing line-ending
  conversion warnings. New Go files were gofmt-formatted; new JS files are
  included in the executed unit/browser suites.

Artifacts: `artifacts/task-gpu-list-chromium/` (broad pre-correction regression),
`artifacts/task-gpu-list-final/` (final Chromium),
`artifacts/task-gpu-list-firefox/` and `artifacts/task-gpu-list-webkit/`.

The prior series regression counted all GPU requests made before switching from
individual rows to series. It now checks specifically that aggregates never
request GPU evidence. A separate timed series-only viewport test asserts zero GPU
reads at all. Mutation/download tests still use fixtures and never run models.

## Remaining Work

Expanded training covers/video posters, optimized thumbnail bytes, larger task
datasets, multi-tab load, usability acceptance and rollout remain open. Production
Gateway, ComfyUI, Ollama, OpenWebUI and mining were not modified, restarted or
invoked for GPU work. Only the local task fixture preview on port 18088 was
restarted for browser verification.
