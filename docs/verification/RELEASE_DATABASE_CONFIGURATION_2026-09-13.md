# F14 Original Database Configuration - 2026-09-13

Status: implemented protected connection configuration and configured recovery
of the original database fence. This is not a complete installation plan, a
prepared restore target or deployment approval. F14 remains open.

## Implemented Boundary

`HostJournal.PrepareDockerDatabaseConfiguration` accepts an explicit PostgreSQL
TCP URL after the original Docker preparation plan has been committed. It checks
the actual PostgreSQL identity against that plan before writing a configuration
intent or private file. It does not create a database, migrate a schema, grant
privileges, publish a port, infer Docker environment credentials or choose a
different endpoint. The caller must provide a reachable, trusted connection.

The URL requires explicit nonempty user, password, host, port, database and TLS
mode. It is parsed and canonicalized with standard URL/network APIs, not shell
tokenization. Duplicate, empty and unknown options are refused. Supported
options are `sslmode`, `connect_timeout` and explicit `sslrootcert`/`sslcert`/
`sslkey` paths. Connection timeout is bounded to 1-30 seconds, default 5. URI
password escaping remains delegated to the existing PostgreSQL driver.

TLS modes are explicit: disable, require, verify-ca or verify-full. Verify modes
require an explicit root certificate file. Client certificate and key must be
selected together. TLS paths must be absolute and canonical; original file
identity, bounded size and hash are retained and checked before use. Referenced
files are not copied into this credential file or treated as a restore archive.

The existing driver can otherwise discover a client certificate in the account's
home directory. When no client certificate is explicitly selected, the prepared
configuration binds its absence and refuses an ambient certificate that already
exists or later appears. This follows the actual
[lib/pq TLS implementation](https://github.com/lib/pq/blob/v1.10.9/ssl.go), rather
than assuming that an empty URI option disables its home-directory lookup.

All ambient `PG*` environment entries are refused when opening this configuration;
the library does not mutate process environment. `pq.NewConnector` and
`sql.OpenDB` then retain a fixed parsed configuration for later physical
connections, as defined by the
[driver connector](https://github.com/lib/pq/blob/v1.10.9/connector.go). The
initial identity probe is not permission for every future pooled connection:
the existing bound-fence API still checks the exact selected physical controller
connection before any fence write.

## Persistence And Recovery

The configuration has its own `prepare_docker_database` intent and byte-hash
receipt. Exclusive file creation, file/directory sync and protected readback
precede acknowledgement. Purpose, installation, operation, original host root,
journal and configuration file identity are bound into the private payload.
Windows uses current-user DPAPI and restrictive ACLs. Linux requires owner-only
local file permissions without claiming encryption. The file is limited to
128 KiB; the URL limit is 32 KiB and each referenced TLS file is at most 1 MiB.

There is one committed original connection configuration per operation. It
cannot be overwritten or regenerated after commitment, and first preparation
is refused after any fence intent, including an unresolved attempt. The ordinary
admin HTTP session remains transient and is not stored with database credentials.
Public journal events and errors contain no URL, password or raw driver failure.

`ReconcileDockerDatabaseConfiguration` resolves only an interrupted private-file
preparation. Absence is recorded without an automatic retry. A complete original
file requires fresh matching database identity, unchanged TLS references, sync
and readback before acknowledgement. Partial, replaced, copied or mismatched
files remain unresolved. This method does not resolve an external service action.

`BeginConfiguredDockerGatewayFence` uses the committed original connection and
the existing full live-plan/admin check. `ResumeConfiguredDockerGatewayFence`
requires neither a new DSN nor an ordinary HTTP cookie. It reclaims only an
already active, matching fence using the original controller token. Closing
the internal pool does not close the borrowed controller connection; the latter
is retained until controller Close and is never transparently replaced.

Once connection configuration is committed, existing fence/stop/reconciliation
methods also require that original file and its TLS references. Losing it blocks
new service actions even if the current DB controller is still healthy. Loss
never clears the durable fence or authorizes credential rotation.

## Verification

- URL boundaries, password escaping, TLS reference replacement/content changes,
  absent-certificate checks, different DB/password, ambient options, prior fence
  attempts, missing/truncated/replaced files, wrong receipts and public redaction
  have targeted PostgreSQL coverage.
- A two-pass race run of the new configuration and old fence/stop cases passed
  in 86.860s before the final fixed-connector change. A subsequent focused
  two-pass race run passed in 5.849s, proving configured fence recovery and a
  fresh physical connection that ignores later ambient PGHOST/PGSERVICE changes.
- The final two-pass race run, after the connector and Windows fixture fixes,
  passed all tests in `internal/release` (163.699s), `internal/database`
  (110.598s) and `cmd/release-tool` (1.030s), using the SCRAM PostgreSQL fixture.
- Repository-wide `go vet ./...` passed; `gofmt -l` reported no changes in the
  eleven Go files touched for this increment. Both modified PowerShell test
  scripts passed parser validation.
- The final `go test -p 1 -count=1 -timeout=12m ./...` passed with PostgreSQL
  and the FFmpeg-capable test image. This included database (52.760s), Gateway
  (117.055s), release (62.682s), store (42.549s), media and agent packages.
  Serial package execution kept the shared fixture isolated between packages.
- Repository-wide Windows amd64 `CGO_ENABLED=0 go build ./...` and
  `git diff --check` passed. Native Windows runtime evidence is the separate
  real-process/Engine gate below, not merely cross-compilation.
- The final native Windows gate passed. A real compiled Docker Gateway used
  committed DPAPI-protected database configuration; the host journal and DB
  controller were closed and reopened without a new DSN before the selected
  container was stopped. Another Gateway remained running and whole-database
  quiescence was correctly not claimed. Actual Engine test: 22.07s.
- Real child processes exited before file creation, after partial bytes, after
  complete bytes but before their receipt, after preparation, and while holding
  the actual DB fence before its receipt. Windows recovered the original
  protected connection/token and reclaimed that fence; process gate: 11.57s.
  DPAPI purpose, broad-ACL refusal and Linux owner-only permissions are covered.
- The native and PostgreSQL test scripts include the new scenarios. Hosted CI
  execution, browser/UI acceptance and GPU workload acceptance are not claimed.

Two test issues were corrected without weakening runtime protections. A receipt
test initially edited only an in-memory history that the journal correctly
reloaded from disk; it now persists a deliberately wrong receipt. A new Windows
crash test initially opened a second handle to a byte-range-locked journal; its
pre-dispatch assertion now reads through the owner handle without releasing the
lock. Password-negative tests use an owned SCRAM-enabled PostgreSQL fixture,
not the Docker image's default loopback trust rule.

After all database-dependent checks terminated successfully, the owned SCRAM
fixture was removed by its full container ID after rechecking its ownership
label, `none` network, absent published ports and absence of persistent mounts.
The fixture-label inventory was empty afterwards. Native runtime gate fixtures
were removed by that script's ownership-checked cleanup.

## Remaining Work

The preparation scope stays `docker_gateway_preparation_v1`. This connection is
for the original observed DB, not a newly restored database. Complete selected
component configuration, native/remote writer obligations, recovery destinations,
coherent database/files/journal backup, verified restore, private candidate
lifecycle, activation and the full release drill remain required. Existing
TLS files and network reachability remain explicit operator prerequisites.

Production services, installed agents, ComfyUI and OpenWebUI were not changed.
