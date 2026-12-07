# Assistant Production Release

Gateway and the separate inference executor were installed on 19 September 2026
at 19:48 MSK. Durable prompt-assistant mode was enabled at 20:01 MSK. This records
the actual deployment, not completion of the full product/redesign plan.

## Installed State

- Gateway version: `v2026.09.20-history.1`, installed at 06:07 MSK; retains assistant.3 and video.1.
  See `ASSISTANT_HISTORY_2026-09-20.md` for the read-time history fix.
- Gateway image:
  `sha256:0a23b0e110ac78be9157ef9d4db5a37ec2341a352cd3f69e24683c90afd31674`.
- Current Gateway container:
  `b87e64508e100a970decf141e15911727bfcbe4e46faf4565a5738ffe3871347`.
- Executor image:
  `sha256:a95dde393c2a11b355de9e14ab796b400237d4f38815c3ce72149041ebfdb0f2`.
- Executor container:
  `aea46fcf5165b0a131982cf9bd94eadc6044351149867cda0b34e6386c96e2fd`.
- Schema: 95. `PROMPT_ASSISTANT_DURABLE_JOBS=true`.
- Private executor URL: `http://inference-worker:8096`; no published port.
- Persistent journal: `ai-access-gateway_inference-outcomes`, mounted read/write
  into the otherwise read-only, unprivileged executor container.
- Readiness from inside Gateway: protocol 2, ready=true, model-access capability 1.
  Runtime is direct (`owned=false`, `ollama_admission=false`), not the separate
  owned-runtime/external-admission feature.
- Catalog choice `gemma-31b` binds the already installed
  `huihui_ai/gemma-4-abliterated:31b`, with a 600-second policy limit. It is text-only
  in this catalog. No weights were downloaded. Administrators may select it;
  other users require an explicit per-model grant. No existing user grants were
  changed during deployment.

The release includes the disconnect fix, cached durable responses, model grants,
administrator controls and user model selection. Previously deployed UI5 LoRA
removal and mobile layout fixes are retained. The current production frontend
always uses durable jobs; it no longer chooses synchronous execution from the
HTML rollout flag. New code is loaded on ordinary navigation; already executing
old JavaScript cannot be retroactively changed by a server deployment. Refresh
is not the recovery workflow of the new client.

## Phone Incident and Recovery Follow-Up

After mode activation, a phone continued calling the legacy synchronous endpoint.
A long request returned HTTP 200 after about 156 seconds; a concurrent retry
received 429. Successful vision answers were retained in encrypted content events
2546 and 2547. Their plaintext was not exported during diagnosis. The old page
did not receive its answer, so server completion is not user-delivery evidence.
GPU work subsequently released and mining leases cleared without forced release.

Candidate assistant.2, which would reject old requests with a refresh instruction,
was withdrawn and never deployed. Its deployment script is explicitly disabled.

Assistant.3 keeps the established durable queue/executor and changes only the
client protocol choice, reconnect handling and temporary-unavailability copy:

- A missing acceptance receipt is checked by request ID. If GET returns 404 and
  the original in-memory payload is still available, it is resent unchanged with
  the same ID. Server idempotency prevents a second model task.
- Receipt acceptance drops that retry payload. Cancellation also drops it.
  Prompts and references are not added to localStorage; only the existing
  account-scoped job pointer persists there.
- An ambiguous rejected recovery POST does not clear the original identity.
  Late original acceptance remains recoverable instead of enabling a duplicate.
- Online/visibility recovery is no longer gated by a stale HTML feature flag.
  Manual prompt edits are preserved, and recovered proposals do not focus the
  textarea. A reload is not required to reconnect an updated client.
- After a full document loss before acceptance, only the pointer survives;
  receipt polling and explicit cancellation fencing remain available. This is
  not an offline outbox that persists arbitrary prompt payloads in the browser.

Verification: 451 Node tests, 35 top-level focused Gateway tests, one actual
Gateway/executor process recovery test with repeated identical POSTs and one model
invocation, 32 Chromium scenarios at 390/768/1440/1920 widths, plus two mobile
scenarios each in Firefox and WebKit. Mobile screenshot was inspected. Browser
tests use synthetic model responses; process tests use isolated PostgreSQL and a
synthetic model, not the production GPU.

Only Gateway was recreated. Executor container and schema 95 are unchanged.
Mining PID 87500 was unchanged across this deployment. Post-deployment checks
found zero active GPU work/leases, 100% GPU utilization, and about 489 W draw.
The three changed JavaScript assets match frozen hashes through public HTTPS.
Artifacts: `artifacts/production-release-20260919-assistant3/` and
`artifacts/playwright-assistant-recovery*-20260919/`.

Real authenticated phone acceptance remains pending. This update does not claim
that the old page received its lost answer or that production durable pause/resume
has been exercised by the synthetic checks.

## Backup and Installation

Artifacts: `artifacts/production-release-20260919-assistant1/`.

Before stopping Gateway, production identity, schema 94, empty AI queues,
unloaded Ollama models, ComfyUI queue and absence of older executors/journal were
checked. The script rechecked work after stopping Gateway. It made a fresh
custom-format PostgreSQL dump and restored it into a network-none temporary
database on tmpfs before activation.

- Dump SHA-256:
  `2DAF9C9223F2D4CA07E7AEBF781F9C339D9C8F6BD56596E791D59CB96B3CF510`.
- Backup/restore counts matched: 7 users, 124 content events, 110 generation jobs,
  zero assistant jobs, schema 94.
- Dump and prior Compose/env are in the ACL-protected `private-backup` directory.
  Access is limited to the current account, SYSTEM and Administrators. Secrets
  were not printed or written to public verification records.
- Only Gateway was recreated and the new executor added. PostgreSQL,
  content-moderator, ComfyUI, training agent and proxies were not restarted.
- Gateway and executor database/cipher settings were compared in memory and
  matched. The durable flag initially remained false while health, migration,
  journal mounting and served assets were checked.
- Mining PID 270312 was unchanged across installation. A later activation
  preflight refused to restart while new AI work existed. After that work ended,
  a fresh idle check allowed activation; mining PID 169100 was unchanged across
  this second Gateway restart. Neither deployment script issued a mining command.

There was no production database restore. The clone was removed after successful
backup verification. The required release and rollback images remain available.

## Verification and Limits

`deployment-result.json`, `backup-verification.json`, `mode-activation.json` and
`public-assets.json` record the installed state. All five checked frontend assets
match the frozen source hashes through the public HTTPS site, not only localhost.

An automated authenticated smoke attempt stopped at login with
`invalid_credentials` using the configured bootstrap credentials. It made only
one login attempt, did not change a password/account/grant, did not activate the
mode at that stage, and did not create its proposed job
`5e420696c4744c3da91b995b0510771e`. The browser tool could not start because of its
local sandbox ACL error. Neither issue was bypassed by creating a session or
resetting credentials. `activation-smoke.json` is a failed-authentication record,
not evidence of a real model test.

After activation, both containers were healthy, there were no assistant jobs,
active GPU reservations or mining leases, and the running miner produced 100%
GPU utilization (6795 MiB reported used). This proves current mining operation,
not pause/resume caused by a durable assistant request.

Still required: authenticated real-model quality/latency, a real phone hide/reopen
or disconnect/reconnect with cached result retrieval, administrator-to-user grant
acceptance, and observation of GPU release/mining resumption after that request.
The user was asked to run the phone check; no success reply has been received.
Synthetic cross-process/journal recovery and browser tests remain valid evidence
at their narrower scope; see `ASSISTANT_RELEASE_CANDIDATE_2026-09-19.md`.

## Rollback

For the assistant.3 client-only follow-up, assistant.1 remains a schema-compatible
fallback. Drain active work and change only the Gateway image back; keep the
executor, journal and schema 95. Do not restore the pre-release database dump.

Original UI5 cannot start on schema 95. The verified compatible fallback is
`ai-gateway-ready:20260919-ui5-schema95`, image
`sha256:1fd0d8e4ef2ac3ddbac916e932a0d1297553ba47767499445b4d4cf2664549e9`.

For rollback, first disable new durable submissions and drain confirmed work;
do not interrupt unknown execution or clear its leases. Preserve the journal
together with the database, stop the executor only after reconciliation, then
switch to the schema-compatible fallback with durable mode off. Do not drop the
new schema or restore the pre-release dump over new user data as an ordinary
rollback. The candidate-to-compatible-UI5-to-candidate transition was rehearsed
on an isolated restored database before deployment.
