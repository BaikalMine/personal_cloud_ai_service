# F07/D06: GPU waiting evidence in the task inspector

Status: implemented and locally verified, not production rollout. This extends the
[owner-scoped backend snapshot](TASK_GPU_SNAPSHOT_2026-09-07.md), not the source
state machines or the GPU admission policy.

## User Experience

The existing task inspector now has a compact, unframed GPU section: translated
reason, a meaningful waiting position when available, the last server check time,
and an icon refresh control. Source state/progress and cancellation remain owned
by their existing handlers. The panel does not turn a reservation into execution,
an expired lease into release, or a failed read into a failed job.

The existing quiet workbench layout, shared controls, Lucide icons and theme
tokens remain in use. Desktop keeps its sticky inspector; mobile retains the
native dialog and pinned source actions. Long error copy wraps at 320px. There
is no animated waiting progress or predicted completion time. The existing
"no estimate yet" message remains separate from actual stage progress.

## Data and Lifecycle

- Authenticated `GET /api/tasks/gpu?kind=...&id=...` returns only the requested
  typed source identity and optional `gpu` snapshot. It uses the same owner/family
  scope as task details. Administrators do not gain cross-owner visibility.
  Missing source/rights and aggregate IDs return 404; no intent returns `gpu:null`.
  Query validation rejects duplicate/extra fields, invalid UTF-8 and NUL IDs.
  Responses are `private, no-store`. No executor endpoint is called.
- The independent read avoids reloading/decrypting full task details when only
  GPU state changes. Other users, resource observations and time-based expiry
  need not change the owner's task revision. No revision semantics were changed.
- `task-gpu.js` owns the selected source's evidence, polling and lifecycle.
  `tasks.js` only binds its presentation and source/access events. A full detail
  response seeds the first snapshot for an identity; later full-detail responses
  cannot overwrite independently refreshed evidence for that same identity.
- An active inspector checks every five seconds, with one in-flight request.
  Failures back off to ten, twenty and then thirty seconds; manual refresh is
  coalesced. Close, source switch, page pause and disconnect abort pending reads
  and clear timers. Return/reconnect requires a new read before showing a position.
- A snapshot older than ten seconds from the request's monotonic start loses
  its position and current reason. This happens even while a slow read is pending.
  A response that itself took more than ten seconds cannot renew the position.
  Server timestamps label the evidence; wall-clock skew cannot extend its age.
- "Recent" is only a bounded-age UI state, not a guarantee of continuously live
  queue data. Every displayed position is explicitly accompanied by its check
  timestamp. The queue may change immediately after any successful read.
- A GPU-only failure removes the position but keeps confirmed source state and
  valid source cancellation. Full connection loss retains source state and
  disables mutations until recovery, following the existing workspace contract.
- Terminal source state alone does not prove GPU release. Such a source keeps
  checking an existing reservation until the GPU block is absent. A terminal
  source without an intent and batch/series aggregates do not poll or fabricate
  one shared waiting position.
- Access failure clears evidence. HTTP 401/403 clears private list and inspector
  content, aborts other reads and prevents late list responses from restoring it.
  HTTP 404 rechecks the source detail with its existing owner/permission handler;
  an unavailable source has no GPU data or mutation actions.
- GPU-only updates keep the same media nodes, scroll, disclosure and focus.
  Refresh does not disable the focused button while its request runs: doing so
  blurred it in Firefox and broke Escape in the nonmodal desktop inspector.
  Busy state is conveyed with ARIA, and the monitor coalesces repeated requests.

## Verification

The read-only preview at `http://127.0.0.1:18088/preview/tasks` supplies fixed
source/GPU fixtures and the existing attributed corpus photograph. Its new
endpoint never connects to a real database, queue, model or GPU. Browser network
interception proves UI recovery, not real executor completion.

- Store snapshot and HTTP detail/GPU checks passed three times with a dedicated
  PostgreSQL 16 Alpine container: network disabled, no published ports, tmpfs.
  The HTTP test changes another owner's priority intent and proves the snapshot
  position changes while the first owner's task revision stays unchanged.
- 131 JS tests passed, including 12 new monitor/normalization tests: strict
  reason/position validation, no overlap, age from request start, future server
  clock, hidden/disconnected/closed state, late identity replies, backoff/retry,
  terminal release, source retry, aggregates and access failures.
- Initial broad Chromium run: 132 passed, 44 deliberate matrix skips, no failures
  across task GPU, tasks, task editor links, notifications and shell. Visuals
  cover 390/768/1440/1920px in both themes and a 320px GPU error. Serious/critical
  axe violations are absent on the audited GPU inspector/theme cases.
- Firefox/WebKit smoke first found the focus loss described above. After fixing
  it, both engine tests passed: eight combinations of engine, 390/1440px and
  light/dark. They exercise refresh, error, retry, Escape, focus restoration and
  action bounds, and report no page JavaScript errors.
- The first full Go run caught the new module missing from the production asset
  registry, although the filesystem preview served it. The module is now in
  `staticJavaScriptAssetPaths` and the version hash. The unchanged embedded-script
  coverage and HTTP byte-equality tests guard its production delivery.
- Final `go test -p 1 ./... -count=1 -timeout=300s` and `go vet ./...`: passed.
  The dedicated tmpfs PostgreSQL container was removed after testing. All Go
  checks used read-only source, offline caches and no GPU devices.
- Final broad UI run on the final resource version: 134 passed, 50 deliberate
  matrix skips, zero failures. This includes the 132 Chromium checks plus the
  two Firefox/WebKit engine tests (eight engine/viewport/theme combinations).
  The GPU suite itself contributes 25 executed Chromium checks across four
  widths, both themes, source families, failure/recovery and the extra 320px case.
- `git diff --check`: passed.

Final artifacts: `artifacts/task-gpu-ui-final/`. Earlier comparison runs remain in
`artifacts/task-gpu-ui/` and `artifacts/task-gpu-browsers-final/`.
The tests produce screenshots and traces without rewriting screenshot baselines.
Desktop light/dark, mobile light and the 320px error screenshots were inspected.
Firefox desktop light and WebKit mobile dark error screenshots were also inspected.

## Remaining Acceptance

F07/D06 and the overall plans remain open. This verifies the selected inspector,
not every task row's thumbnail/nearest action, list-level GPU presentation,
historical series browsing, large data sets, real-GPU admission or full usability
acceptance. The existing task/source handlers still govern actual cancellation,
retry, source retention and result permissions.

Five-second per-inspector reads are not the F12 shared hub or a 1/10/50-tab load
result. Live session-expiry invalidation of all streams, queue load measurements,
controlled production rollout and the broader F04/D10 acceptance are separate.
Only the fixture preview was restarted; production Gateway, ComfyUI, Ollama,
OpenWebUI, mining and real GPU work were not changed or invoked.
