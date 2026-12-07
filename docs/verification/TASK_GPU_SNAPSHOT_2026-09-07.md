# F07/D06: owner-scoped GPU snapshot for task details

Status: locally verified backend slice. The selected inspector and its freshness
follow-up are documented in [GPU task UI](TASK_GPU_UI_2026-09-07.md). Complete
F07/D06 acceptance remains open.

## Contract

`GET /api/tasks/detail` includes an optional `gpu` object for generation,
training and individual captions. It contains only `code`, optional `position`,
and `snapshot_at`. There are no work/owner/executor IDs, phase, credentials,
lease deadlines, internal messages, progress percentages or predicted durations.
Batch/series aggregates do not invent one queue position for their children.

The store resolves the owner-scoped source, current GPU intent, eligibility,
global waiting rank, holder and executor observation in one SQL statement/MVCC
snapshot. It does not call executors, renew waiting intents, expire leases or
write any coordinator state. An administrator does not gain cross-owner access.

- Generation and training bind by exact kind and public source ID.
- Captions prefer their durable `inference_work_id`; otherwise they use the exact
  nonempty current run token. A restarted durable consumer retains its original
  inference binding. A reset/unbound attempt never inherits an older attempt by
  prefix, dataset or most-recent timestamp. Legacy calls whose run token has
  already been cleared cannot be reliably attributed and are not guessed.
- Position counts all eligible waiting intents on that resource, including
  other users and assistant jobs, but exposes none of their identities. It
  excludes holders, expired intents, cancelled intents and disabled/expired
  accounts. Ordering uses the admission policy's ten-minute priority head start
  and ID tie break; it is not the position in the filtered task list.
- A cancelled, terminal, expired-intent or unavailable-owner source has no
  positive waiting position. An owned reservation has no waiting position.
- An uncertain holder or expired held lease means `executor_unconfirmed`, even
  before reconciliation changes the stored state. This is not proof of release.
- A live owned lease reports `gpu_reserved` until its recorded phase is running;
  it does not treat reservation or dispatching as proof of execution.
- A fresh busy observation or active external permit reports `external_work`.
  A stale observation reports `executor_unavailable`, including formerly idle
  or busy observations. A valid idle snapshot at position one reports
  `admission_pending`, not permission or a promise to start.
- Missing/released/cancelled GPU intent omits the block. Source existence and
  permissions are still enforced independently of whether an intent exists.

Codes also include `gpu_running`, `cancellation_pending`, `source_terminal`,
`owner_unavailable`, `intent_expired`, `gpu_in_use`, and `waiting_turn`.
The block is evidence at `snapshot_at`, not a continuously fresh state. The
source detail and this GPU read are separate snapshots; consumers must not infer
an atomic source/GPU transition or replace the source state with the GPU code.

## Verification

Dedicated PostgreSQL 16 Alpine: network disabled, no published ports, tmpfs data.
Go 1.26.6 Alpine tests share only that container's network namespace, mount source
read-only, use existing module/build caches, and have no GPU access.

- New store integration test passed three times. It covers exact priority and
  aging order against `AcquireGPUWork`, disabled/expired accounts and intents,
  cancellation, absent intent, unknown/stale/busy observations, external permits,
  live/expired/uncertain holders, reservation/dispatch/running distinctions,
  terminal/released sources, owner/family scope, and absence of private fields.
- Read-only behavior is checked by comparing holder state/update timestamp and
  resource revision before/after inspecting an expired lease.
- Training identity, caption attempt isolation, durable recovery and reset are
  exercised with real rows. Existing owner-scoped detail tests are extended to
  assert the optional block for generation and training and its absence when
  no coordinator intent exists.
- `go test -p 1 ./... -count=1 -timeout=300s`: passed, including the extended
  HTTP detail test. The dedicated PostgreSQL container was removed afterward.
- `go vet ./...` without networking: passed. `git diff --check`: passed.

No frontend assets changed and no browser acceptance is claimed for this slice.
No migration, scheduler change, production restart or real GPU job is required.

## Remaining Work

The [selected inspector follow-up](TASK_GPU_UI_2026-09-07.md) renders translated
reasons and timestamp/freshness, clears stale position claims and refreshes GPU
data independently of `user_task_revisions`. Those revisions intentionally have
not been redefined: another user's queue movement, lease expiry or external
resource changes need not change the source revision. Future list consumers must
also avoid caching this block indefinitely behind task-list SSE events.

List/batch presentation, large-queue load evidence, shared F12 fanout, live
session invalidation, responsive/browser acceptance, real-executor F04 checks
and controlled release remain outstanding. This does not complete the roadmap.
