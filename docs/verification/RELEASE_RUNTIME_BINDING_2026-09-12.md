# F14 Normal Runtime Database Binding - 2026-09-12

Status: locally tested coordinator-facing observation, not an installer, host
attestation or deployment authorization. F14 remains open. Production, installed
agents, ComfyUI and real GPU services were not changed.

## Implemented Boundary

- `database.BeginRuntimeBinding` retains a dedicated physical session with two
  distinct random exclusive bigint advisory locks. Their nonzero random class
  avoids the existing class-zero runtime/controller locks. No DDL or DML.
- The request exposes backend PID and class only. The two random object values
  remain in PostgreSQL and are hashed with the PID, class and protocol domain.
- `store.ObserveRuntimeBinding` reads through the same store used by the app.
  Its `pg_locks` query includes the observing session's current database OID,
  advisory key format, mode, grant status, PID and class, and requires exactly
  two matches. A globally visible lock in another database cannot satisfy it.
- `GET /admin/release/binding` uses existing ordinary admin auth and LAN rules.
  Non-GET, malformed/duplicate headers, query variants, restore-drill and
  validation mode are rejected. Responses are `no-store` and contain the actual
  running build/contract report. No operation-token authentication bypass.
- `release.ObserveGatewayDatabase` verifies exact trusted manifest bytes and all
  package files before HTTP, uses only literal-loopback origins, and disables
  proxy use and redirects. Requests, headers and bodies have explicit bounds.
- Strict JSON, schema, normal mode, challenge echo, expected build/contracts and
  live original-session proof must all match. Closing or killing the backend
  invalidates the observation; no healthy pool connection can replace it.
- Every outcome discards the dedicated connection and its locks. Public reports
  omit cookies, proofs, URLs and copied server errors, and always report
  `scope=runtime_database_binding` and `deployment_authorized=false`.

The caller owns the ordinary admin session and must obtain it from an already
trusted target. The helper never logs out that existing session. Direct or
session-affine PostgreSQL is required; transaction pooling is unsupported.
The challenge performs no DDL/DML. The normal authentication middleware can
refresh `sessions.last_seen_at`; this is not a claim of zero SQL writes across
the full authenticated HTTP request. No release/workload/schema mutation is
introduced by the binding route.

## Evidence

All database execution used a new PostgreSQL 16 container with `--network none`,
no published ports, a tmpfs data directory and no production data mounts. Test
runners shared only that container's network namespace. Tests create isolated
random databases and remove them through their existing fixture cleanup.

Targeted integration command:

```text
go test -p 1 -count=1 -timeout=180s -run 'RuntimeBinding|ValidationSmokeActual' -v ./internal/database ./internal/gateway ./internal/release
```

Passed: database 0.565s, gateway 0.063s, release 13.782s.

- Same database, different database in the same cluster, exact lock count,
  shared/two-int/replaced lock rejection, terminated backend, cancellation,
  invalid bounds, replay rejection and lock/schema cleanup.
- HTTP fabricated/stale proofs, other database, changed PID/class/build/mode/
  schema, extra JSON fields, trailing JSON, cache/type/size errors, forbidden
  responses, and redirects. Redirect destination receives no request.
- Missing/bad credentials, remote origins, bad/missing manifest identity and
  tampered files all fail before HTTP. Public report/error redaction is checked.
- Real freshly built/stamped **normal-mode Gateway**, real PostgreSQL and real
  DB-backed session authorization on both listeners: admin success, ordinary
  user/forged/anonymous refusal, wrong-database refusal, no new generation/GPU
  work and no remaining challenge locks.
- Existing real restricted candidate and release-tool smoke test rerun after
  extracting the common stamped Gateway fixture builder.

The actual Gateway executable is real. Source/image archives in its test package
are synthetic fixtures, not OCI installation evidence or a deployable release.
No real password was used; test admin/user sessions are inserted only into the
new synthetic database and use the application's normal token hashing/auth path.

The existing PostgreSQL CI stages now include `RuntimeBinding` for database,
Gateway and release packages. This records the gate definition, not hosted CI
execution. Broader regression results are recorded below.

## Regression Follow-Up

The first full PostgreSQL Go run failed in the existing
`TestLiveHubDeduplicatesBatchesAndCoalesces` assertion, not in runtime binding.
The test read channel length without the hub mutex while the producer performs
a drain-then-send replacement under that mutex. It could observe the temporary
empty channel. The final queued-state assertion now takes that same mutex,
copies the queued value and unlocks before asserting. Production live-hub code
and its scheduling, queue size and coalescing behavior are unchanged.

An isolated 100-run race attempt before the test fix did not reproduce the
intermittent failure (9.139s). This does not erase the failing full-run result.
After the test fix, the same 100-run race command passed (9.013s):

```text
go test -race -count=100 -timeout=120s -run '^TestLiveHubDeduplicatesBatchesAndCoalesces$' ./internal/gateway
```

The full PostgreSQL regression rerun passed after the test fix:

```text
go test -p 1 -count=1 -timeout=240s ./...
```

Database 55.471s, Gateway 119.278s, release 17.362s and store 43.968s; all other
packages passed or reported no test files. The complete process exited zero.

The two-pass targeted race gate passed before that test-only fix:

```text
go test -race -p 1 -count=2 -timeout=180s -run 'RuntimeBinding|ValidationSmoke' ./internal/database ./internal/gateway ./internal/release ./cmd/release-tool
```

Database 3.366s, Gateway 1.731s, release 26.375s. The release-tool package compiled
but had no matching direct tests; its actual subprocess CLI is exercised by the
release package's smoke integration test. The parent tests use race detection;
fixture executables themselves are built normally by their explicit helper.

Full `go vet ./...` (also repeated after the test-only fix), Windows/amd64
`CGO_ENABLED=0 go build ./...`, syntax parsing of `scripts/test.ps1`, and
`gofmt -l` on the changed Go files passed. The Windows build is a cross-build, not
native Windows database integration or installed-agent acceptance.

`git -c core.safecrlf=false diff --check` passed. No browser screenshots, JS
suite or real GPU acceptance were rerun for this backend-only change; previous
UI acceptance remains separate evidence. No screenshot baselines were changed.

All test processes completed. The exact temporary PostgreSQL container was
re-inspected as network-disabled, with no ports or bind mounts and tmpfs data,
then removed after the final tests. Existing production/preview containers were
not removed or restarted.

## Remaining Work

This detects configuration mixups, not a hostile runtime or privileged database
attacker. PostgreSQL lock visibility is not a cryptographic platform identity.
The host driver must inspect immutable installed executable/image identity,
startup arguments, mounts and exact running process. A successful report is a
point-in-time observation and cannot authorize later mutation on its own.

Persistent host operation ownership, bounded service control, coherent database/
file/journal backup and prepared restore, integrated stage execution, explicit
activation, post-activation recovery and the end-to-end failure-injection drill
remain required by `RELEASE_COORDINATOR_DESIGN_2026-09-12.md`. No mutating operator
command or new migration was added by this step.
