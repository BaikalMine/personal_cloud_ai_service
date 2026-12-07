# F14 Selected Docker Service Control - 2026-09-13

Status: implemented internal Gateway fence/stop/reconciliation primitive. This
does not complete the installation coordinator or authorize production rollout.

## Implemented Boundary

`DockerHostPlan.RuntimeRecoveryBinding` derives the original physical database
binding from the private observed plan. Its pre-fence epoch remains explicit.
The saved plan and original recovery token must both have committed receipts.

`BeginDockerGatewayFence` repeats full package, normal-admin HTTP, process,
executable and database observation before journalling a fence intent. The DB
controller verifies database identity on its exact physical connection before
any fence write. A different database cannot be fenced first and rejected later.
`WithActiveFence` checks ownership, operation, epoch, manifest hashes, original
token and physical database both before and after a trusted host callback.
Existing runtime connections need not yet be quiescent: stopping those writers
is the purpose of the service-control step.

`ResumeDockerGatewayFence` only reclaims an already-active matching fence, using
the original protected material. It does not require the now-fenced normal HTTP
endpoint and cannot create a missing fence. A pending fence intent is acknowledged
only when the existing active control row is observed under controller ownership.

`StopDockerGateway` requires that fence receipt and live controller. It checks
both package directory identities and complete packages, explicit Engine ID,
full container/image IDs, process ID, start time, restart count, executable bytes
and private configuration before dispatch. The journal intent is flushed before
one fixed POST to `/v1.47/containers/<full-id>/stop?t=<0..120>` over the explicit
local transport. No Docker context, aliases, proxy, redirect, ordinary HTTP
cookie, broad Compose command or native PID kill is used. The timeout includes
the requested grace period. No mutating CLI mode has been added.

A 204/304 response alone is not success. Fresh inspection must show the original
container lifetime exited with PID zero, no paused/restarting/dead/OOM/error
state, a valid finish time, and unchanged image, configuration and mounts. Docker
runtime NetworkSettings may be cleared when stopped, so those runtime addresses
are not incorrectly required to stay equal. The controller and protected host
material are rechecked before an applied receipt. Public errors and receipts
contain no raw Docker configuration, token, DSN or transport diagnostics.

## Uncertain Outcomes

`ReconcileDockerGatewayStop` performs GETs only for the exact pending target,
including its original grace parameter. A matching stopped lifetime can resolve
the intent. Still-running, missing, replaced, restarted or conflicting containers
remain unknown. Even a still-running unchanged container is not evidence that a
lost request will never execute. No stop retry, token rotation, fence removal or
next host effect is inferred from a transport error or controller loss.

The host lock excludes cooperating release owners, not privileged external
Docker administrators. Stop has no atomic StartedAt precondition. Pre-dispatch
checks detect already-observed changes, but this is not an atomic transaction
between PostgreSQL, host files and Docker, nor attestation against a hostile
Engine. External service changes must be operationally excluded during release.

## Verification

- Initial targeted race/PostgreSQL tests passed: release 23.277s and database
  3.544s. They cover actual DB ownership plus a fake Engine for exact one-POST
  dispatch, durable intent before dispatch, lost acknowledgement, delayed stop,
  host-owner/controller reopen, no replay, and changed-runtime refusal.
- The native Windows gate passed. Its actual Engine test compiled and packaged
  a real Gateway, created only labelled fixtures, observed a fresh plan, fenced
  PostgreSQL and stopped the selected full-ID container. An unselected Gateway
  remained running. `TryQuiesce` correctly stayed false because unselected
  fixtures still held runtime connections. Actual Engine test: 31.27s.
- The same native run passed host journal, protected plan, DPAPI/ACL and real
  child-process/runtime-recovery regressions. The parent cleaned up its owned
  containers, image, network and temporary files.
- Additional coverage verifies a controller from a different database, loss of
  the controller after stop, missing original private files, wrong epoch/grace,
  and pending fence recovery before/after the actual DB write.
- Two complete race passes passed release 128.261s, database 125.506s and
  release-tool 1.038s. The final pending-fence test cases were subsequently added
  and are included in the full current-tree regression below.
- Full current-tree `go test -p 1 -count=1 -timeout=12m ./...` passed with isolated
  PostgreSQL and the local Go 1.26.6/FFmpeg 8.1.2 test image. Selected package
  times: database 53.859s, Gateway 114.693s, mediaprobe 2.616s, release 44.841s,
  store 42.178s. This includes the latest before/after fence-recovery cases.
- The final two-pass race run of all new Gateway fence/stop cases plus the
  physical-DB fence test passed: release 48.311s, database 5.194s, including
  pending fence recovery before and after the actual control-row write.
- Full `go vet ./...`, Windows/amd64 `CGO_ENABLED=0 go build ./...`, gofmt checks
  for all seven changed Go files and `git diff --check` passed.

The full-regression harness required two corrections, without production-code
changes. The first attempt ran packages concurrently against one shared fixture
database, causing schema-reset/TRUNCATE collisions and deadlocks; that owned
runner was stopped. A sequential attempt passed database/release/store but failed
media-dependent tests because the release-only race image had no ffprobe. The
successful full rerun used `ai-gateway-thumbnail-tests:20260907`, with its Go and
ffprobe versions verified, and retained `-p 1`. Future full PostgreSQL regressions
must keep both requirements; the release-only race image is not the full media
test harness. No tests or media validation rules were weakened to obtain a pass.

The Docker fixture uses a synthetic release package and test credentials, not a
production installation. UI/GPU acceptance and hosted CI execution are not
claimed. Production services, ComfyUI and installed native agents were untouched.
The dedicated tmpfs PostgreSQL was removed after all DB tests, following full-ID,
ownership-label, mount and unpublished-port verification. Shared build/module
caches were preserved.

## Remaining F14 Work

The saved scope remains `docker_gateway_preparation_v1`, not an executable
installation recipe. Complete component/connection configuration, coherent
backup and restore, candidate private listeners, validation process lifecycle,
activation, post-activation recovery and the full isolated release drill remain
open. This stop primitive selects Gateway only and does not imply that every
writer has stopped or that data is ready for a coherent backup.
