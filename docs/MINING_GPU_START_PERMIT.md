# Mining GPU start permit: experimental agent protocol

This protocol is disabled by default and is not ready for production rollout.
Gateway can opt in with `MINING_GPU_START_PERMIT_ENABLED`; both GPU guards and
fenced mining must be configured. Migration 118 remains unregistered. Do not
enable the flags until the complete deployment and recovery protocol is verified.

The opt-in agent settings are `require_gpu_start_permit` and
`gpu_start_permit_database_url`; `require_fenced_commands` must also be true.
The agent checks the permit schema and connects to the database at startup.
Protect the database credential and restrict it to the required permit and GPU
resource operations. An unavailable database or rejected claim cannot start
the controller.

Authenticated `GET /v4/capabilities` reports whether permits are required and
the current `owner_session`. An authenticated `POST /v4/start` takes `session`,
positive `revision`, `miner` and `permit` (`id`, `instance_id`, `token`,
`command_sha256`). The permit must have been reserved against the current
agent session and the exact normalized miner request. The agent serializes
the claim and start with its command gate, and a committed claim cannot be
replayed. A restart changes the session and invalidates delayed commands.

When enabled, v1/v2/v3 starts and v1/v2 updates are rejected. Updates can
restart mining internally, including on rollback. Stops and observations keep
their existing protocols. When disabled, existing command behavior is
unchanged and `v4/start` is unavailable.

When durable receipts are enabled, capability also advertises
`durable_start_receipts`. The separate `v4/start-durable` records `unknown`
before claiming the permit and records `started` only after a confirmed start.
A duplicate reads the receipt without another start. Receipt lookup works after
agent restart; an unknown outcome does not prove physical quiescence.
The `started` receipt is historical and is not proof the miner is still running.
Lookup can use the persisted session, revision and command digest without
persisting the permit token; auto-vision resume intent is not yet wired.

The agent retains the permit after success, failure, cancellation or an
ambiguous claim. A matching stop can release it only after the owned Windows
process group is stopped and the agent confirms process quiescence. There is no
timeout-based release. An ambiguous claim in a live agent can be reconciled by
a matching stop and physical quiescence proof; the agent retains the permit
identity before attempting the claim. The identity is held in the live agent;
after an agent restart it is not automatically recovered, so the permit may
remain occupied indefinitely. Durable recovery, rollout ordering,
Windows physical-stop validation and checks for work started outside the
guarded agent are still required. This protocol does not fence an unmanaged
miner or GPU executor.

Ordinary GPU admission is not yet integrated with this permit: work outside
the staged auto-vision path can wait on the miner before its pause stage.
Do not enable this mode for the existing general pause/resume workflow.

An unregistered experimental migration and `PrepareWaitingInferenceMiningLease`
provide an atomic waiting-work/miner/permit binding for assistant and caption
work; auto vision also binds and rechecks its verification and source identity.
The staged worker path creates a preparation and one-shot durable `v3/stop`
intent, then uses the prepared acquisition path only after the agent confirms
quiescence. It requires the staged durable admission guard, both GPU guards,
the permit-enabled agent and durable receipts. These migrations and the guard
are not enabled for production.

Terminal inference release still requires executor evidence; an unconfirmed
stop remains fenced. A claimed stop is not yet automatically reconciled after
source cancellation or an agent-owner restart. An uncertain durable guard
callback retains its fence and requires separately verified recovery. Mining
already stopped before preparation, generation, training and external executor
paths remain outside this staged auto-vision entry path.
