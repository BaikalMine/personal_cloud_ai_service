# Durable GPU admission fence: recovery contract

Status: general recovery design only. No production recovery endpoint or
time-based fence removal is implemented. Migration 122 and the durable guard
are staged and opt-in. The original guard call may remove its own token after
its callback has actually returned successfully or with a definite outcome,
using a fresh connection under the same advisory lock if its session was lost.
This self-cleanup does not apply to an unknown callback error or a crash.

## Why the existing record is insufficient

The singleton records a random token and creation time, not the identity or
incarnation of the process running the callback, the callback's completion, or
the identities and outcomes of all external commands it could have issued.
Loss of the PostgreSQL session releases the advisory lock while the callback
can still run and send a delayed request. A missing process heartbeat, an idle
GPU, a successful health check, a timeout, the age of the row, or an empty
queue does not establish that this cannot happen later. A database snapshot or
rollout with an old guard participant can also invalidate assumptions.

Never clear this fence merely because the advisory lock is available. The
status reader is diagnostic only and is not a recovery authorization. There
is deliberately no generic administrative delete API or timed expiry.

## Required protocol before a recovery API can exist

1. Before the callback can produce a side effect, durably bind the fence to a
   unique owner process incarnation, callback identity and generation, and a
   complete registry of executor targets and stable command identities. The
   registry must include commands whose send or acknowledgement is uncertain.
2. A trusted supervisor must prove that exact owner incarnation and callback
   have terminated and cannot resume or issue further requests. A missing
   heartbeat or PostgreSQL session is not such proof. If termination cannot be
   proved, recovery remains blocked.
3. For every registered target, obtain fresh authenticated evidence tied to
   its executor incarnation and fence generation: either the exact operation
   is terminal, or a durable higher-generation barrier rejects all earlier
   commands, including delayed and replayed requests. A health response, a
   client cancellation, or an unconfirmed response is insufficient. Verify
   that no target is omitted and that executor restarts invalidate stale proof.
4. Under a new exclusive admission lock, atomically verify that the singleton,
   owner incarnation, target registry, command identities and evidence still
   match the same generation. Persist an auditable recovery receipt and clear
   exactly that fence in the same transaction. Failure, ambiguous commit,
   incomplete evidence, or lost lock must not permit new admission; recovery
   after an ambiguous commit must inspect the receipt and never repeat a side
   effect.
5. All guard participants and executors must enforce this protocol before it
   is enabled. A legacy process, different database/schema, failover without
   the committed fence, or a bypassing agent makes the proof invalid. Restore,
   failover and deployment need their own fencing and reconciliation procedure.

The store cannot derive these proofs from its current tables. In particular,
accepting an unchecked caller boolean or a generic success callback would move
the vulnerability into the recovery API rather than remove it.

## Synthetic acceptance tests for a future implementation

- A callback remains suspended after its advisory session dies; a competitor
  cannot enter and recovery cannot succeed, even after arbitrary clock advance.
- Owner process termination alone is insufficient when any command is unknown;
  missing, expired, stale-generation, wrong-target or partial receipts fail.
- An old delayed request is rejected after a new executor barrier; executor
  restart invalidates earlier receipts and requires a new barrier.
- Recovery racing a callback, a new guard, owner replacement, executor restart,
  duplicate request, database disconnect and ambiguous commit never produces
  two admitted mutations. Retry reads a durable receipt rather than repeating.
- A fully verified termination and complete set of current receipts permits
  exactly one compare-and-swap clearance; stale token and foreign generation
  cannot clear a replacement fence. No recovery endpoint is exposed without
  authenticated, authorized and audited operator or supervisor identity.
- Test both durable opt-in and disabled legacy modes on disposable local
  PostgreSQL with synthetic executors only; assert no real GPU, miner or user
  data are touched.

`TestGPUAdmissionDurableFenceDisconnectIntegration` checks blocking and the
completed-callback self-cleanup path. It is not an implementation or validation
of recovery for a callback that has not returned or has an unknown outcome.
