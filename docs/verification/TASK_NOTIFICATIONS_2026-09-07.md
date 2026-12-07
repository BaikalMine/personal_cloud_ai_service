# F07: task notifications and durable caption series

Implemented and locally verified. No production migration or rollout occurred.

## Contract

Migration 72 extends the existing notification table to exactly one generation,
training or caption-series source. Existing generation IDs, events, read timestamps
and preferences are preserved. Terminal training transitions create one event per
training job; inserts of historical terminal rows do not generate a new event.

Caption enqueue resolves existing/new jobs under row locks, then records a bounded
series in the same transaction. Its deterministic ID binds owner, dataset and a
sorted set of exact job IDs/run versions. Duplicate and reordered submissions
reuse the same retained series. There is no fabricated historical dataset-wide
group or migration backfill of series.

A run version advances only when a terminal caption job is explicitly reopened.
Retry creates a new one-item series; old membership and terminal counts remain
unchanged. Members retain attempt state after result cleanup or retry and expose
whether that exact attempt is still available. Concurrent completions serialize
aggregate finalization and create one notification. The final state and notification
commit with the source transition, not in a best-effort background callback.

Success/error preferences apply to all sources. The active count includes individual
generation, training and caption jobs, never an additional count for their series.
Series are bounded to 500 retained records per owner and expire 30 days after their
terminal aggregate; cleanup removes their notifications too. The schema contains
no extra prompt, image or result plaintext. A caption error/cancellation summary
does not prove that a remote GPU process has stopped; existing settlement checks
still govern retry.

Notifications link to owner-scoped task details. A series inspector shows the
recorded counts and members; available attempts open their caption task, while a
superseded/deleted attempt is identified as unavailable. Caption details link back
to their latest series. The ordinary list still contains individual caption rows.

Browser notifications use per-record tags, owner-scoped stored IDs and Web Locks
where available to serialize two same-origin tabs. Without Web Locks, the existing
storage/tag fallback and in-page set remain, but cross-tab exactly-once delivery
is not claimed. Actual OS delivery and browser permission behavior were not tested.
An expired-login response clears notification content and stops client updates;
server-side live session invalidation/shared fanout remains F12 work.

## Evidence

- Full `go test -p 1 ./... -count=1 -timeout=300s` passed on Go 1.26.6 with a
  dedicated PostgreSQL 16 Alpine instance: tmpfs data, no published ports, no
  external network, read-only source and no GPU devices.
- After the final missing-owner guard, migration, store and task-detail tests
  passed three times. They cover upgrade from 71 without rewritten events/work,
  migration reapplication, no historical series invention, owner isolation,
  reordered/duplicate enqueue, concurrent finalization, transactional rollback,
  retry preserving the old attempt, success/in-app preferences, combined active
  counts, training deduplication, read ownership, retention and owner deletion
  with an active series.
- Node regression: 115 passed.
- Final `go vet ./...` passed without external networking. The temporary database
  was removed after verification; the read-only UI preview remains available.
- Playwright 1.62.1: `task-notifications.spec.cjs` plus `tasks.spec.cjs`, 53 passed,
  three deliberate viewport skips. Four widths, both themes, notification-to-task
  navigation, unavailable historical attempts, training download link, two-tab
  Web Locks deduplication, repeated revisions, expired login and existing task
  interactions. No real browser/OS notifications were emitted: Notification was
  mocked, while the same-origin Web Locks/storage behavior was real.
- Screenshots and axe checks passed for the series/theme cases. Desktop series
  and mobile light notification examples were visually inspected. Artifacts are
  in `artifacts/task-notifications-ui/report` and `test-results`.

This focused browser run does not certify all legacy screenshot baselines,
Firefox/WebKit, real-model behavior, OS notification delivery or usability.

## Remaining

F07/D06 and the full roadmap remain open: verified GPU wait details, complete
training/caption editor and repair deep links, row thumbnails/nearest actions,
historical-series browsing/bulk actions, broader source/permission/browser
acceptance and deployment. F12 still owns shared revision fanout and live session
invalidation. F04 real-GPU acceptance and F06 independent baseline/review remain
unaffected. Migration 72 requires a matching Gateway binary; old-binary rollback
against this schema is not certified. No production service, mining process or
real model/GPU job was changed or invoked.
