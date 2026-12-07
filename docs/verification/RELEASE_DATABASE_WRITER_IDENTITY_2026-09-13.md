# Restore Writer Identity And Input Barrier

Date: 2026-09-13. Scope: F14, internal restore process lifecycle.
Status: verified locally on Linux and Windows. Not deployed. F14 remains open.

## Implemented

`runPreparedDatabaseWriter` starts the verified single-process client with only
its stdin pipe and null diagnostics inherited. Before copying any archive byte,
it observes the child and invokes a synchronous, context-aware preparation
callback. The callback must persist and synchronize its private record before
returning success. Failure or cancellation kills and reaps the child, leaves the
input offset unchanged, and returns only the existing sanitized error.

`runPreparedPostgreSQLRestore` retains the fixed single-transaction arguments,
deadline, explicit environment and before/after executable identity checks.
Existing unprepared entry points delegate with a nil callback and retain their
previous behavior. No public install/restore action is enabled by this change.

The private process identity contains platform, PID and creation time. Linux also
binds kernel boot ID and PID namespace device/inode, verifies that procfs belongs
to the current namespace, and reads starttime after the final comm delimiter.
Windows obtains PID and creation FILETIME from the actual CreateProcess handle.

`databaseProcessExited` is read-only and never signals a recorded PID. Linux
uses a pidfd and starttime; Windows uses a limited-query/synchronize handle and
creation time. A changed creation time distinguishes a different process at the
same PID. A changed Linux boot proves that the old writer cannot remain alive;
a different namespace in the same boot remains unknown. Malformed metadata,
access errors and unsupported process-observation facilities fail closed.

## Verification

- Linux process tests: `go test -race -count=3 -timeout=2m -run
  '^Test(DatabaseWriter|DatabaseProcess)' -v ./internal/release`, PASS, 21.209s.
  Covers identity round-trip, live/exited state, input barrier, refusal,
  cancellation, parent death before input, existing streaming parent-death and
  cancellation behavior, and argument/environment isolation.
- Parser/validation tests cover unusual Linux comm bytes, invalid start times,
  metadata shape and namespace/boot mismatch branches. Changed creation times
  are simulated metadata cases, not a claim of forced kernel PID reuse or reboot.
- `scripts/test-release-runtime.ps1` with `golang:1.26.6-alpine`: PASS. Native
  Windows identity/barrier/parent-death tests and existing Job Object, spool,
  DPAPI/ACL, journal and real Docker Engine checks pass. The Engine scenario
  took 31.38s; it stopped only its selected temporary Gateway.
- `scripts/test-release-archive.ps1` with `golang:1.26.6-alpine`: PASS, two runs
  with `-race`; release 198.140s, database 9.516s. Real PostgreSQL 16 pg_dump and
  pg_restore verify successful restore, preparation refusal without consuming
  archive bytes or changing the target, broken archive, DDL cancellation and
  coordinator death during DDL. The latter reads the recorded child identity,
  proves that child has exited, and separately checks SQL rollback and fences.
  Existing archive, TLS, target-creation and crash-recovery regressions pass.
- Whole-project `go test -race -p 1 -count=1 ./...`: PASS in the isolated
  `ai-gateway-thumbnail-tests:20260907` image with its media dependencies. No
  database URL or live Engine was supplied to this unit/regression run; those
  integrations were exercised separately by the maintained gates above.
- `go vet ./...` and Windows/amd64 `CGO_ENABLED=0 go build -p 1 ./...`: PASS.
- `gofmt -l` on all 13 changed Go files: empty. PowerShell AST parsing of both
  changed gate scripts and `git diff --check`: PASS. The latter used a per-command
  safe-directory setting for this workspace, without changing Git configuration.
- Archive fixture label `8d256ae4e2c043fcb1c5a10f`: both container and image
  inventories empty after the script's cleanup. All invoked test/build sessions
  completed; no background helper from this stage is left running.

The first focused offline test did not start because the cached image's default
GOPATH was `/root/go`, while the module volume was mounted at `/go/pkg/mod`.
The repeated test explicitly set `GOPATH=/go` and passed without network access.
No dependency or test expectation was weakened.

## Remaining Boundary

This is a prerequisite for a journaled restore attempt, not its implementation.
The callback is an internal sequencing contract; production persistence of the
attempt and child-start records, their protected binding to the archive, target,
tool and journal, and SQL outcome reconciliation remain to be implemented.
Process-test JSON files are fixtures, not evidence of that durable protocol.

Child exit alone does not prove transaction commit or rollback. It does not
authorize acknowledging, retrying, deleting or adopting an uncertain restore.
Recovery must additionally prove original and target ownership, current SQL
quiescence, expected catalog/data/fence state and the original bound attempt.
A bootstrap OID alone is insufficient. Full coherent backup, install plan,
activation, rollback and release drill remain open.

Windows native PostgreSQL-client execution, real GPU work and production
installation were not performed. Production, ComfyUI and OpenWebUI were not
changed. Maintained test scripts completed their temporary-resource cleanup.
