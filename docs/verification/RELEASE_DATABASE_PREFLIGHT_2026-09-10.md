# F14 Read-Only Database Preflight - 2026-09-10

Status: verified locally. This is the database-observation portion only. F14 installation,
workload fencing, release smoke and migration-aware rollback remain open.

## Implementation

`internal/release/preflight.go` reads actual migration identities and workload
counts in one PostgreSQL read-only, repeatable-read transaction. The observation
has a 15-second deadline. Migration rows and text are bounded; queries address
the public schema explicitly and never read user content, credentials or host
paths. Errors expose a stable stage and optional SQLSTATE, not raw DSN errors.

The actual catalog must match the declared previous package and be a known
prefix of the trusted reader's catalog. The candidate is compared to actual DB
state, not only to another manifest. A new catalog requires prepared restore;
unknown/newer reader schemas are not guessed. Missing expected tables are errors.

Fifteen observations cover mining leases, legacy generation, suggestion scans,
generation jobs, training, captions, GPU work, inference, assistant jobs,
executor permits, caption series, unresolved legacy output/input cleanup and
training/ComfyUI storage operations. Categories not introduced in an older known
catalog are explicitly not applicable. Counts can overlap across job adapters.
Queued work and expired held/uncertain leases are not treated as completion.
`closed_unconfirmed` storage outcomes remain blockers for this observation;
the tool does not claim that they represent a currently running deletion, nor
does it clear their durable outcome fences.

`release-tool --mode database-preflight` verifies both package directories,
then connects only via explicit `DATABASE_URL`. It emits a structured report and
returns failure for database blockers or operational errors. A clean observation
still returns `deployment_authorized=false`; no install command uses it yet.

## Verification

- All 15 categories were exercised against real PostgreSQL with unfinished and
  terminal fixtures; all generation stages, held/uncertain expired leases,
  reserved/running/closed permits and unresolved cleanup outcomes were covered.
- Catalog mismatch, older candidate, future catalog, simulated known older
  catalog, missing table and cancellation were checked. The checksum-corruption
  test verifies that the observation does not repair or migrate the database.
- A deliberately injected write query was rejected by PostgreSQL with SQLSTATE
  25006, proving the actual transaction is read-only.
- A concurrent insert made after the migration snapshot was established was
  absent from that observation and present in the next, proving snapshot
  consistency and absence of stale-report reuse.
- The actual Linux CLI was compiled and run against the accepted synthetic package:
  clean JSON/exit zero, blocker JSON/exit one, missing DATABASE_URL and rejection
  of incomplete previous files before any database access all passed.
- The CLI fixture is enabled by `RELEASE_TEST_PACKAGE`; ordinary database tests
  do not require a built package. `scripts/test.ps1` now runs the database and
  CLI argument tests in its existing PostgreSQL stage. Full package/installer CI
  is not claimed by this addition. PowerShell parsing passed.
- Full Go suite with isolated PostgreSQL and Python guard integration passed:
  Gateway 118.045s, store 43.074s and release 4.726s. The optional real-package CLI
  test ran separately with its fixture enabled; it is not silently counted in
  the full suite where that fixture variable was absent.
- Two race passes of release and release-tool, including the real CLI fixture,
  passed (release 37.110s, command 1.026s). Full `go vet ./...`, Windows/amd64
  cross-build and `git diff --check` passed. No native Windows preflight database
  execution or complete hosted CI run is claimed.

Focused command:

```console
go test -count=1 -timeout 120s ./internal/release ./cmd/release-tool -run DatabasePreflight -v
```

`TEST_DATABASE_URL` targeted the isolated test container;
`RELEASE_TEST_PACKAGE` pointed at
`artifacts/f14-release-package-20260910-accepted` (synthetic only).

The first integration attempt exposed a missing role in a test-user fixture;
a later expanded fixture updated two GPU rows when only one was intended.
Both fixtures were corrected, and the complete focused run passed. Neither
failure was hidden or converted into a skip.

No production database, running application, agent, ComfyUI or GPU workload was
accessed. Test databases were uniquely named, created inside a network-isolated
tmpfs PostgreSQL container and removed after their tests. The temporary container
was also removed after checking its identity and isolation. This is not evidence
that production is currently idle or ready for cutover.

## Remaining Gate

The observation is not a lock, backup, full DDL audit, runtime version proof or
agent health check. It does not close the race between observation and admission.
It also does not coordinate concurrent schema changes; cutover checks need the
schema/workload fence before their final observation.
The next implementation must bind an immutable candidate to the real running
release, establish a durable workload fence, prepare and verify recovery, perform
component-scoped installation and authenticated smoke, then either commit the
release or execute the appropriate rollback. User-run ComfyUI must not restart
for Gateway-only changes. The legacy git-reset/rebuild path is still unchanged
and must not be described as safe.
