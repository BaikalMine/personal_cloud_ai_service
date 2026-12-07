# F14 Runtime Database Fence - 2026-09-12

Status: verified locally for cooperative Gateway and inference-worker database
connections. This is a foundation for coordinated release, not a managed
installer, admission-drain workflow or production cutover acceptance. F14 remains
open. No production application, agents, ComfyUI or GPU workloads were changed.

## Implemented Contract

Migration 93 adds a singleton durable release-control record with protocol 1,
monotonic epoch, operation identity, ownership-token hash and previous/candidate
manifest hashes. The initial state is open. A subsequent active fence is never
cleared by startup, migration replay, controller close or controller failure.
Public state omits the token hash; the original token is not persisted.

Gateway and inference-worker now use `database.OpenRuntime`. Every physical pq
connection takes a shared session advisory lock before checking the durable
record. The original pq connection is returned, preserving transactions,
prepared statements, cancellation and session-reset behavior. Idle pooled
connections still count. Direct or session-affine PostgreSQL is required;
transaction-pooling proxies are not supported.

Beginning a release atomically prevents new runtime connections. Existing
connections may continue work while draining. A controller may claim database
quiescence only after obtaining the exclusive runtime lock, which requires all
cooperating physical connections to close. Losing one connection cannot conceal
other active or idle connections. Controller ownership uses a separate session
lock, a compare-and-swap epoch and an operation-bound token.

Quiescent database callbacks use the exact controller connection and check its
locks and durable identity before and after successful work. Connection loss or
manual lock removal cannot transparently substitute a different pooled session.
Explicit unfencing requires current ownership and the exclusive runtime lock;
even then, normal startup remains blocked until that controller connection closes.
Late requests for a completed operation cannot reopen it.

Missing, corrupt or unsupported control state fails startup. A missing table is
allowed only for pristine or pre-93 bootstrap. This permits the first schema
upgrade; it does not establish safety for older binaries without this protocol.
`RESTORE_DRILL_MODE` does not bypass the fence. A restored active record must stay
active until a future validated recovery workflow deliberately handles it.

Startup review exposed media-spool cleanup before database admission. Gateway
now performs it after `OpenRuntime` succeeds. A fenced startup therefore does
not remove media files belonging to the release being protected.

## Verification

- Real PostgreSQL tests exercise two pooled connections, backend termination,
  idle connections, controller contention and failure, durable resume, wrong
  token, stale epoch, repeated unfence and completed-operation replay.
- Missing table/row and malformed record tests reject implicit repair. Pristine
  bootstrap and a real catalog through migration 92 both upgrade successfully.
- A table lock deliberately stalls connection admission until context expiry;
  the failed connector leaves no advisory lock preventing exclusive ownership.
- Serializable transactions, prepared inserts, commit, rollback and physical
  session reuse preserve both normal query behavior and the shared runtime lock.
- The actual Gateway and inference-worker commands are built and executed with
  a synthetic environment against a persisted fence whose controller has closed.
  Both fail promptly with the fence error in normal and restore-drill modes.
  Sentinel media files remain unchanged, worker outcome storage is not created,
  no bootstrap user is inserted and the durable fence is unchanged.
- Both actual commands still emit their `release-runtime-fence` protocol report
  through `--version-json` while fenced. No real host configuration is inherited;
  all synthetic service endpoints and bind addresses are loopback.
- Full `go test -p 1 -count=1 -timeout 240s ./...` with isolated PostgreSQL passed:
  database 45.010s, Gateway 120.009s, store 43.896s, release 4.927s.
- Two complete race passes of database, buildinfo and inference-worker passed:
  database 94.121s, buildinfo 1.057s and worker 1.024s.
- Full `go vet ./...` and `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`
  passed. This is a Windows cross-build, not native Windows database acceptance.
- Targeted `gofmt -l` returned no files and `git diff --check` passed.
- `TestComfyStorageRealGuardIntegration` ran separately with
  `COMFY_GUARD_TEST_PYTHON=python3` and passed in 1.510s. The ordinary full Go run
  did not set that optional variable; its skip is not counted as guard evidence.
- The existing CI entry point calls `scripts/test.ps1`. Its PostgreSQL stage now
  includes all `RuntimeFence` tests, including actual process startup, without
  removing any existing checks. PowerShell parsing passed. A hosted CI run is
  not claimed.

The initial focused process run passed in 11.760s. Additional cancellation,
old-schema and transaction tests then passed in the full and race runs. Database
tests create randomly named disposable databases and remove only their own data.
The PostgreSQL container had no published ports, used network isolation and
tmpfs storage, and was removed after verifying its identity and mounts. This is
not evidence of production idleness.

The optional preflight CLI package fixture from September 10 contains migration
92 and was not relabelled or modified. `RELEASE_TEST_PACKAGE` was unset during
this full run, so that optional real-package test is not counted as current
93-catalog package acceptance. Its earlier evidence remains historical.

## Remaining Release Work

The API has no mutating CLI or HTTP endpoint and does not authorize deployment.
It does not verify the supplied manifest hashes against packages or running
processes, stop services, inspect GPU work, create a backup, validate a candidate
or decide whether unfencing is justified.

The next coordinator must bind verified packages to actual running components
and the database, stop or pause all declared writers, observe workloads under
the verified fence, prepare a coherent backup and tested restore, validate the
candidate without normal user/background admission, perform authenticated
route-specific smoke, then explicitly activate or recover under the same fence.
Gateway-only updates must never restart user ComfyUI.

Legacy binaries, arbitrary SQL clients and unmanaged writers do not participate
in cooperative advisory locks. Initial protocol rollout must explicitly prove
their absence. Ordinary restore-drill mode is not a complete candidate-validation
traffic gate. In-place database replacement and recovery of a copied active gate
are not implemented by this foundation. The legacy git-reset/rebuild updater is
unchanged and must not be described or used as migration-safe rollback.
