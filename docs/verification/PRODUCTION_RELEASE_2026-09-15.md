# First Ready-Function Release, 15 September 2026

Status at 14:06 Moscow time: Gateway and the compatible training agent are
installed in production. Retry r4 completed at 14:00:44 after fresh Windows UAC.
Readback verified the intended image, build version, schema 94, retained record
counts, agent contracts, HTTP health/readiness/login and unchanged other services.
The user approved a first production release of Gateway and a compatible LoRA
training agent. Other agents, ComfyUI, PostgreSQL, moderator and OpenWebUI are
outside the restart scope. Existing opt-in flags remain unchanged.

Follow-up at 14:33: the Gateway image/version/container are still unchanged
and healthy; both login entry points and ComfyUI return 200. A separate
OpenWebUI update replaced its container at 14:22:37 with v0.11.3. Thus the
unchanged-other-services readback above describes 14:06, not the later state.
The native [delayed-asset login check](THEME_FIRST_CONTENT_2026-09-15.md)
records the later browser results and Docker growth to 45.32 GiB. This task
did not perform that OpenWebUI update or restart Docker during those checks.

## Candidate

- Gateway version: `v2026.09.15-ready.1`.
- Base revision: `01e7a2f9192cc38c6860fd8a0b2113301a24b5b6`.
- Build explicitly reports `modified=true`; the base revision alone does not
  identify the included uncommitted work. A frozen 1,107-file source inventory
  records individual SHA-256 values. This is not a clean managed package.
- Immutable Gateway image:
  `sha256:a31415888f2b2fee798c8ad8dcd11d4574dfcf868700459309d965bb33a8a5a2`.
- Windows training-agent SHA-256:
  `c2d28bc1968085d9f6e489762870e536d8fe67e1264f7ea5f9b0634de3cf765b`.
- Evidence and private backup material are under
  `artifacts/production-release-20260915-r1/`, with inherited access removed and
  access granted only to the current user, SYSTEM and Administrators.

## Installed Result

The r4 helper was confirmed at 13:57:48 (PID 34596) and passed the revised
read-only console-host preflight before publishing readiness. The procedure
made a fresh quiesced backup, replaced the training agent, privately migrated
the production database from 52 to 94 with workers/upstreams disabled, verified
dataset integrity, then activated only the Gateway service.

Installed Gateway container:
`9b569ca49fa68ef67679d85ec456f11bfd5ab2d85b9fe8dcb692ab29682f0a3d`.
Its immutable image matches the candidate listed below, and the running binary's
`--version-json` reports `v2026.09.15-ready.1`, the expected base revision,
`modified=true`, Go 1.26.6 and Linux/amd64. The Compose service now selects
`ai-gateway-ready:20260915-r1`; the previous image remains available.

At 14:02 and 14:06, readback confirmed:

- The Gateway is healthy; schema maximum and migration count are both 94.
- Compared with `ai_gateway_pre_20260915_r4`, the working database retains
  7 users, 68 content events, 33 media records, 64 generation jobs, no training
  jobs, 1 ComfyUI settings record and 4 userdata records.
- The installed training binary matches the candidate SHA-256. Activity
  protocol 1 returns idle with zero active/pending/unconfirmed jobs. Both
  existing profiles are ready and advertise `repeat_protocol=1`.
- The native agent configuration and production `.env` are byte-for-byte
  unchanged. No opt-in feature or automatic cleanup was newly enabled.
- Health, readiness, public login, LAN administrative login and native ComfyUI
  return 200. No error signals were found in the seven captured startup log
  entries; this is not a substitute for functional acceptance.
- ComfyUI remains PID 4152 with its 13 September start time. PostgreSQL,
  moderator, OpenWebUI and both proxies retain their original container IDs
  and their 11:40 start times. No private migration container remains.

The dataset check reports success with an empty production inventory (0 datasets,
snapshots, assets and bytes), not verification of a populated production LoRA
collection. The first post-install profile projection used the wrong field name
`repeat_protocol_version` and therefore recorded null; the follow-up reads the
actual `repeat_protocol` field and verifies value 1. The agent did not lack the
protocol.

Final backup material and receipts are in the restricted `attempt-r4` directory:

- Database clone: `ai_gateway_pre_20260915_r4`.
- Dump SHA-256: `93fc5fb6aff830c8c50119575eb893c9c549ccf800dfabff6fbd4805326e129c`.
- Spool SHA-256: `4c81fa3764d4c5b634d4d926ad05c1df8edc5fc31ba787c0ffcf4664ed6c9e0f`.
- `deployment-result.json`, `training-install-r4-result.json`,
  `post-install-verification.json`, `post-install-data-and-profiles.json`,
  `production-dataset-check.json` and private startup log.

Both archive hashes were verified after activation. First-attempt backups and
receipts are also retained. Since normal access has reopened, do not restore
an old database automatically over possible new writes.

Docker still has 14 images and 8 persistent volumes. Its VHDX is now
42,215,669,760 bytes (39.32 GiB), retaining 11.22 GiB of physical savings against
the pre-maintenance 54,268,002,304-byte file. The increase since 13:28 includes
release backup/database work. No post-release Docker/WSL shutdown or additional
compaction was performed; previous/candidate images and recovery data are kept.

Authenticated route smoke was completed on the isolated restored database before
release. A real signed-in production user journey, GPU/training quality and the
full D10 acceptance matrix were not performed here. The first delivery is done;
the entire product/redesign goal is not.

## Verified Rehearsal

An online custom-format PostgreSQL dump of 115,554,637 bytes was restored into
an isolated, disposable tmpfs database. This online rehearsal dump is not the
final quiesced rollback backup. Production remained running throughout.

The candidate applied migrations 52 through 94 on the restored copy. The
following counts were unchanged before authentication fixtures were added:
7 users, 68 content events, 33 media records, 64 generation jobs, no LoRA
training jobs, 1 ComfyUI settings record and 4 userdata records.

Health, readiness, login/static routes and the dataset integrity command passed.
A disposable administrator was added only to `gateway_restore` for ordinary
browser authentication. Twenty enabled routes returned 200 with no uncaught
JavaScript exceptions. Public suggestions returned the expected 404 because
the existing production feature flag is disabled; the administrative history
page remains available. The fixture account never entered production.

The initial HTTP harness could not reach published ports of the internal Docker
network from Windows. The process itself was healthy and had completed all 94
migrations. Final probes ran inside that same isolated network without relaxing
its isolation. Additional harness corrections replaced a stale bootstrap
password with the disposable test account and corrected the service route to
`/admin/services/comfyui`. These were not application fixes. All disposable
database, browser and Gateway containers and the rehearsal network were removed;
the temporary environment file was removed after each completed run.

The installed training-agent returns 404 for `/v1/activity`. The new Gateway
requires this observation for GPU admission, so Gateway alone is not a compatible
release. The user explicitly approved including the training-agent update.
Native training-agent/loratraining tests passed. A short-lived candidate agent
with a separate empty data root returned protocol 1, `idle`, zero active/pending/
unconfirmed jobs and two ready existing profiles. No training was submitted;
the probe process and its private configuration were removed.

## Production Boundary

Read-only checks found no active generation, training, mining leases, reserved
inputs or unbound generation requests. Native ComfyUI's queue was empty. The
original Gateway container is still `c72d0a10ae38`, image `5386d742d097`, and the
production database still has schema 52. These observations must be repeated
immediately before stopping admissions, not reused as a future permit.

The prepared deployment script requires current administrator readiness and an
unchanged original runtime. It stops only Gateway, captures a quiesced database
clone plus dump and spool archive, requests the compatible training-agent swap,
and runs the candidate privately with workers and upstreams disabled before
opening normal production access. It retains the old binary/configuration and
database for pre-activation recovery. Once normal activation begins it does not
automatically restore an old database over newly admitted writes.

The first UAC helper was confirmed at 12:26 but its eight-minute preparation
window expired at 12:34 without an installation request. It exited without any
production change. The second UAC confirmation did not arrive within the
deployment command's three-minute wait. At 12:42 it was cancelled with a
persistent marker: delayed approval cannot start installation. No installation
request or production-stop command was issued. A fresh operator-present UAC
attempt is required; do not reuse the cancelled helper attempt.
Chat permission is not a Windows administrator token. No completed deployment,
production migration or installed-agent replacement is claimed here.

## Deployment Safety Verification

The prepared, still-cancelled scripts were tightened without changing the frozen
application source, candidate image or training binary:

- Ready/request/result records and each progress stage are published once from
  a flushed temporary file in the same private directory. Existing records are
  never overwritten. Duplicate stages and previous execution evidence block
  another deployment attempt.
- Helper observation matches both PID and process start time. A result file
  alone is insufficient: the helper must also have exited. A still-running or
  unconfirmed helper prevents reopening the old Gateway during recovery.
- Both pre-activation database renames run in one transaction. The tested
  PostgreSQL 16 fixture retained the original database name and both datasets
  when the second rename failed. Successful recovery retained schema markers
  52 and 94 in the expected separate databases.
- Compose recovery reverses only the image-selection line changed by this
  attempt. An unrelated edit survives; a concurrent change of the selected image
  causes a refusal, not a whole-file overwrite.

Final tests passed on Windows PowerShell 5.1.26100.9444 and PowerShell 7.6.5,
each with its own isolated, network-disabled tmpfs PostgreSQL fixture. They
covered concurrent readers during publication of 40 immutable JSON records,
duplicate/locked record refusal, temporary-file cleanup, helper lifetime checks,
all eight recovery-admission combinations, actual Compose patches and the SQL
success/failure cases. The respective evidence directories are
`safety-test-b76e0e592d9a47f6a1d80b981f6dfa59` and
`safety-test-ff245a38b1d04be892ed72d71363f21f` under the private release root.
Assertion totals include repeated concurrent reads and are not test-case counts.
All five scripts also passed parsing in both shells without executing deployment.

Earlier test failures exposed a PowerShell null-string binding difference,
transient missing-file observation during replacement, and Windows PowerShell's
lazy child-process handle. The final design removes mutable progress-file
replacement entirely; the test retains the child handle before waiting for its
exit code. No failed run is presented as a pass.

These are scoped safety tests, not an end-to-end installation or crash/power-loss
recovery rehearsal. They do not close F14 by themselves. The cancelled r2 marker
remains present; no new UAC request or installation request was issued.

Readback at 13:07 Moscow time verified all 1,107 frozen source hashes and both
candidate artifact identities. Production retains the original Gateway image,
schema 52, 7 users and the original training binary/configuration. Native ComfyUI
and training-agent process lifetimes are unchanged. Four checked HTTP entry
points return 200. Docker retains 14 images and 8 volumes; no safety-test
container remains. The VHDX is still 41,410,363,392 bytes (38.57 GiB). No final
backup, deployment-stage, installation-request or deployment-result record
exists. No service restart or repeat compaction was performed in this block.

## First Production Attempt And Retry

At 13:35:46 the operator confirmed the separate r3 UAC helper (PID 37296).
The cancelled r2 script and its marker were preserved. The production procedure
then stopped only Gateway, made a quiesced database clone
`ai_gateway_pre_20260915_r1`, a custom-format dump and a spool archive.
`backup-final.json` was published at 13:37:19 with SHA-256 values:

- Dump: `1b47cfae53f33df27e0362a78d26de497f6bf0e1fd3c2f0403f37a463114564a`.
- Spool: `4c81fa3764d4c5b634d4d926ad05c1df8edc5fc31ba787c0ffcf4664ed6c9e0f`.

At 13:37:21 the helper refused installation because its original rule rejected
every child process. The observed child was the existing Windows console host,
not a training worker: `conhost.exe`, PID 7276, parent 3936, created on
13 September at 18:40:21.140266 Moscow time. The helper had not stopped the agent
or replaced any binary. It exited with a failure receipt. The procedure observed
that exit and reopened the original Gateway at 13:37:22; its receipt at 13:37:23
records `activation_started=false` and `previous_gateway_restarted=true`.
No migration was run in this attempt. ComfyUI and other services were not stopped.

The retry is isolated under `artifacts/production-release-20260915-r1/attempt-r4/`
with the same restricted ACL and unchanged candidate image/binary. All first-
attempt records and backups remain intact. It uses a new backup database name,
`ai_gateway_pre_20260915_r4`, and a fresh helper identity, never a rewrite of a
completed request or receipt. The original r3 scripts are unchanged.

The revised child check permits only the observed console host with its exact
PID, parent query, creation time, System32 executable path, no children, valid
Microsoft signature and SHA-256
`e449bce01f275cd08f3d4e64bb73b3b43ae845a0dbdb3e6131426e66537705e5`.
Other children still refuse installation. This check now also runs before the
helper publishes readiness, so a preflight refusal does not require another
Gateway outage. It runs again before replacing the agent.

At 13:48, the r4 UAC launcher is still live and Windows has consent process
39560 in session 1; neither an r4 readiness record nor result exists. This is an
actual pending Windows request, not a claim that the operator has approved it.
The old Gateway health endpoint returns 200. Read-only SQL confirms both the
working database and the r1 backup contain schema 52 and 7 users. Dump/archive
hashes were verified again, and the original installed-agent hash is unchanged.

## Plan Scope

The original F14 roadmap requires build identity, compatibility, a scoped
release runbook, preflight/smoke, prepared restore where needed and CI coverage.
It does not require a large automatic installer as a prerequisite for shipping
ready functions. Additional coordinator work must not silently expand the
release's acceptance criteria. Real GPU/quality evaluation, full role/device
acceptance and unfinished opt-in integrations remain separate open items.

Docker is already running again. At 12:39 the VHDX is 41,410,363,392 bytes
(38.57 GiB), versus 54,268,002,304 bytes before the completed earlier compaction:
about 11.97 GiB of physical savings remains. The candidate adds one deliberate
image to the prior 13; the previous production image is retained for recovery.
No repeat Docker/WSL shutdown or compaction was performed during this release
preparation. Reusable image/cache cleanup must preserve both release images and
the recovery materials until the release is accepted.

Final readback at 12:44 Moscow time: original Gateway and training-agent bytes
are unchanged; the database is still schema 52 with 7 users. All four checked
Gateway/ComfyUI/native-preview entry points return 200. ComfyUI retains PID 4152
and its 13 September start time. Docker has 14 images, 8 volumes and no remaining
disposable release-drill containers. Unused build-cache pruning with `until=48h`
reclaimed 0 B. The VHDX size is unchanged from 12:39. The waiting UAC launcher
terminated after the persistent cancellation marker was written; the deployment
wait also terminated. No required command session remains running.
