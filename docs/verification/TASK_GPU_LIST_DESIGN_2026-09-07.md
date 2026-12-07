# GPU Status in Task Rows

Status: implemented and locally verified. See
[implementation evidence](TASK_GPU_LIST_2026-09-07.md). Not production acceptance.
Extends F07/D06 and the existing selected-inspector GPU snapshot; does not
change source state machines, admission, executor control or lease ownership.

## Read Contract

- Add a read-only, private/no-store GET endpoint for a bounded batch of explicit
  source identities. Proposed route: `/api/tasks/gpu-snapshots?task=kind:id`.
  Repeat `task` for up to 32 identities. Only generation, training and individual
  caption jobs qualify; batches and caption-series aggregates do not.
- Validate query keys, count, ASCII identifiers (1-200 characters), kinds and
  duplicates before reading. The 32-item bound also keeps maximum valid request
  lines within ordinary proxy limits. Owner and effective permissions come from
  the authenticated request, never query parameters.
- Return one common snapshot timestamp and an entry for every requested key.
  Each entry has identity, `available` and nullable `gpu`. Missing, foreign and
  inaccessible sources are indistinguishable. A globally expired session or
  lost task access uses the existing 401/403 contract.
- Resolve all sources, exact caption attempts, resources, queue ranks, expired
  leases and external permits in one SQL statement. Do not call the existing
  single-source method once per row or decrypt any source payload.
- Refactor the existing single-source method to delegate to the common batch
  implementation. Preserve its not-found behavior and every reason-precedence
  rule; existing integration tests are mandatory regression evidence.
- Use a requested-identity CTE (paired arrays with ordinality), independently
  scoped source union, selected work, distinct resources and resource-partitioned
  eligible waiting ranks. Final left joins retain missing requested identities.
  `gpu_work` already has a unique `(kind,job_key)` constraint.
- Caption identity must continue to bind the recorded inference work ID, or
  the current `job_id:run_token` fallback. Never substitute an earlier attempt.
- Queue ordering keeps the existing priority head start, readiness and account
  eligibility rules. Return only the owner's source identity and rank/reason,
  not another user's IDs, tokens, payloads or raw coordinator rows.

## Browser Contract

- Observe only visible source rows, including visible expanded package children.
  Exclude aggregates and cap the request at 32 rows. Reconcile changed viewport
  membership with a short debounce; stale replies cannot update a different set.
- A separate list monitor may share normalization and timing constants with
  `task-gpu.js`; it must not destabilize the existing inspector monitor. Register
  any new module in the production asset registry and template loading order.
- Poll once per five seconds while connected and visible, independently of the
  source task revision. A source's terminal state does not prove GPU release:
  retain monitoring until an observed GPU block becomes null. Active sources
  with no intent keep checking for admission.
- Evidence expires ten seconds after monotonic request start, not response
  receipt or server wall time. A slow response or future server timestamp cannot
  renew a position. Use one expiry scheduler for the watched set.
- Clear position claims on expiry, failed read, disconnection, hidden page or
  removal from the watched set. Resume requires fresh evidence. Do not replay
  positions from session storage or indefinitely cache behind task SSE revisions.
- The mobile inspector occludes the list, so pause list reads while it is open.
  Desktop can retain one batch list read and the existing single inspector read.
  This is bounded polling, not completion of the F12 shared hub/load work.
- Validate the entire response before accepting any entries: exact requested
  identities, uniqueness, availability flags, nullable normalized GPU blocks
  and a consistent snapshot timestamp. Missing sources trigger source-list
  revalidation; access loss uses existing private-content invalidation.

## Presentation

- Keep the confirmed task state, cancellation controls, row order, media nodes,
  selection, scroll and focus unchanged on GPU-only updates.
- Add a compact reason and optional verified position beneath source information,
  with an explicit check time. Do not show a fictional percentage or derive the
  GPU position from task-list order. Empty/no-intent observations need no invented
  queue status. Stale/error states may retain the check time but not the rank.
- Use existing 12px minimum utility text and shared theme roles, allowing wrapping
  at 320px. Do not add a live region to every row or announce the entire list on
  each background read. Keep accessible row names aligned with visible evidence.
- Manual refresh should also request fresh list GPU data. A GPU-only outage must
  not mark the source failed or disable otherwise valid source cancellation.

## Required Evidence

- Store/API: multiple source kinds and resources, exact caption attempt,
  priorities, unrelated owner's queue movement without source revision change,
  readiness and lease expiry, external permits, terminal-but-held sources,
  owner/permission separation, missing IDs, limits, duplicates and malformed
  requests. Confirm a common timestamp and mutation-free reads.
- Monitor unit tests: no overlapping reads, viewport changes, late responses,
  monotonic age, slow/future-clock replies, retries/backoff, null/terminal release,
  hidden/disconnected state, malformed/missing entries and access failure.
- UI: one batch for visible rows, no per-row detail polling, independent refresh,
  stale-rank removal, scrolling/closed groups, mobile inspector pause, stable DOM
  and focus, unchanged source actions, both themes and 320/390/768/1440/1920px.
- Run existing selected-GPU, task actions/history/source-editing regressions and
  production asset checks. Verify screenshots and appropriate cross-engine cases.
  Use only the fixture preview and isolated temporary databases, not production
  Gateway, ComfyUI, mining or real GPU work.

Current source locations: `internal/store/task_gpu.go`,
`internal/domain/task_gpu.go`, `internal/gateway/task_gpu.go`,
`internal/gateway/static/task-gpu.js`, `internal/gateway/static/tasks.js`,
`internal/gateway/static/tasks.css`, `internal/gateway/templates/tasks.html`.
