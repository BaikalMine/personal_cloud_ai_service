# Journaled Database Target Creation

Status: locally verified internal target-creation stage. This is not a production
restore, installation, activation or rollback command. F14 remains open.

## Implemented Boundary

`HostJournal.CreateDockerRestoreDatabase` requires the committed Docker plan,
original protected connection, original recovery token, applied source fence,
selected Gateway stop and a committed PostgreSQL archive. It holds the original
physical controller connection and both SQL ownership locks across creation.
Both packages, stopped service and source database properties are checked before
and after the SQL work. No service action is issued by target creation.

The target hash binds the operation, original epoch and exact archive completion
receipt. Only its generated `gateway_restore_` database name is used; callers
cannot supply an arbitrary destination URL or name. The target URL changes only
the database component of the protected original URL, preserving explicit
credentials, endpoint, TLS mode and bound certificate files.

A `create_restore_database` intent is durably recorded before `CREATE DATABASE`.
The command uses `template0`, never `IF NOT EXISTS`. An existing name is refused;
there is no adoption, overwrite, drop, rename or cleanup of an uncertain target.
The observed target must have the original cluster/server/postmaster identity
and a different database OID. Bootstrap installs the existing active runtime
fence before a completion record can be written. Runtime admission stays closed.

The protected completion file binds its own identity, installation/journal/plan,
archive receipt, original connection receipt, target connection and physical
identity, bootstrap relation OID and completion time. Windows uses the existing
current-account DPAPI and private ACL rules. Linux uses owner-only files and does
not claim encryption. File and directory synchronization precede acknowledgement.
The public receipt and host journal contain hashes, not connection URLs, role
names, database names, comments, credentials or application data. `restored` is
explicitly false.

## Database Properties

New PostgreSQL 16 archives capture database properties in the same read-only
transaction as the exported snapshot and check them again after the dump. The
protected archive record carries owner OID/name, encoding, libc/ICU provider,
collation/ctype, ICU locale/rules, stored and actual collation version, tablespace
OID/name, connection limit, database flags, ACL/grantors/grant options, database
and role-in-database settings, comment and security labels.

Creation preserves these values and verifies the target's catalog values exactly.
ACLs are applied in grant-dependency order using existing roles. Role defaults
are changed only for the new database OID; global role definitions, memberships,
role-wide defaults and tablespaces are not created or modified. The configured
account must already have the required creation, ownership/SET ROLE, tablespace,
inspection and bootstrap privileges. No permission is granted automatically.

PostgreSQL's [CREATE DATABASE contract](https://www.postgresql.org/docs/16/sql-createdatabase.html)
explains the template0 and outside-transaction behavior. Its [server implementation](https://github.com/postgres/postgres/blob/REL_16_STABLE/src/backend/commands/dbcommands.c)
checks tablespace CREATE permission when an explicit tablespace is supplied.
Database-level properties cannot be left to the non-creating
[pg_restore invocation](https://www.postgresql.org/docs/16/app-pgrestore.html).
List-valued settings follow PostgreSQL 16's
[dump utility distinction](https://github.com/postgres/postgres/blob/REL_16_STABLE/src/bin/pg_dump/dumputils.c):
quoted commas, doubled quotes, empty lists and embedded CRLF are preserved.

This stage supports PostgreSQL 16 and normal connection-enabled, non-template
source databases with matching stored/actual collation versions. Other versions
and unsupported property/privilege combinations fail closed. An old archive
without property metadata remains readable as an archive but cannot acquire
invented target-creation evidence from the current source database.

## Recovery Semantics

`ReadDockerRestoreDatabase` checks committed historical creation evidence,
including the original archive bytes and protected connection files. It is not
a live target-state check or permission to restore/activate.

`ReconcileDockerRestoreDatabase` requires the matching pending intent, resumed
original source authority and quiescence. Only an original complete protected
record allows it to reconnect to the exact target, resume its active fence,
verify the bootstrap OID and properties, resynchronize the record and acknowledge
creation. It never creates a database, bootstraps a table or repairs properties.

Missing, truncated, replaced or inconsistent records remain `unknown`. An absent
database after a creation intent also remains `unknown`; this version provides
no automatic retry or abandoned-target deletion. A real database created before
the completion file is retained with source admission still fenced. An explicit
operator recovery policy is still required for that condition.

## Local Evidence

Real PostgreSQL 16 tests cover creation, source preservation, no restored witness
data, closed target runtime admission, duplicate/existing target refusal,
source-property drift, missing/replaced records, target-property/fence changes,
and reopening the source controller and host journal. The target suite passed
twice with `-race` in 51.834 seconds.

Separate helper processes exit without cleanup defers before CREATE, after actual
CREATE/bootstrap/property work but before the file, after the completed file and
after acknowledgement. Only the complete-file cases reconcile to applied.

Property round-trips cover default and configured databases, dependent ACL
grants, comments, database and role-specific defaults, embedded quote/comma/CRLF
identifiers, and ICU locale/rules/collation versions. Together with file-context
and old-archive compatibility tests, they passed twice with `-race` in 19.669
seconds. The full release/database suites also passed once with `-race`
(160.166 / 67.087 seconds) before the final additional file/property cases.

Both maintained scripts passed with the final production code and added
permission tests. The archive/restore/target gate ran twice with `-race`
(207.096 seconds for release, 16.135 seconds for database), including real
PostgreSQL clients, TLS, process crashes and the runtime-driver regression below.
The native Windows gate passed target DPAPI/purpose/ACL checks (0.70 seconds),
all previous host file/recovery checks and the actual Docker Engine scenario
(28.77 seconds). These are native Windows file/process/Engine checks; actual
target creation and PostgreSQL-client integration ran on Linux, not Windows.
Both scripts completed their owned-resource cleanup.

Repository-wide `go vet ./...`, Windows/amd64 `CGO_ENABLED=0 go build -p 1 ./...`,
PowerShell syntax checks for both maintained scripts and `git diff --check`
also passed. Read-only `gofmt -l` reported no changes for all 16 Go files touched
in this increment.

After the runtime fix, the complete affected-package suites passed twice with
`-race` against the isolated PostgreSQL server:

- `internal/release`: 400.856 seconds;
- `internal/database`: 141.598 seconds;
- `cmd/release-tool`: 1.031 seconds.

Repository-wide `go test -race -p 1 -count=1 ./...` also passed in the prepared
FFmpeg/FFprobe test image. This was the network-disabled unit configuration;
database/Engine integration was covered by the separate gates above. An earlier
attempt used an image without FFprobe and failed only the mandatory media
dependency checks; the corrected run did not skip or weaken those tests.

The final archive gate's container/image ownership-label inventories were empty.
The manual PostgreSQL fixture was inspected by its full ID and ownership label:
network mode `none`, no published ports, no persistent mounts and a tmpfs data
directory. It was removed after its test processes exited, and its label
inventory was then empty. All test sessions completed; no development test
process or database from this increment remains running.

## Runtime Regression Found

The first native Engine run exposed a startup panic in the existing runtime
connector. `runtimeDriverValue` closed a raw `driver.Rows` both explicitly and
with a defer. Unlike the `database/sql.Rows` wrapper, this driver's close is not
idempotent: lib/pq 1.10.9 can race its cancellation watcher and attempt to store
a nil context error on the second completion.

A deterministic regression test failed before the fix with two closes for
successful and close-error results. The helper now closes exactly once in a
defer, preserves earlier errors, propagates a close error and returns no value
on failure. Its existing copy of driver-owned byte buffers remains intact.
Ten `-race` runs passed afterward (2.495 seconds), including 100 consecutive
direct-driver PostgreSQL queries with a live cancellable context per run.
The native Gateway startup/stop gate then passed, including the final run above.

## Still Required

Creation is deliberately a separate host effect, not `prepare_restore`, a
coherent backup receipt or a restored-data claim. The existing managed restore
runner still needs a journaled restore-attempt coordinator using this protected
target, durable process-owner identity, SQL outcome reconciliation and explicit
retry rules. Candidate configuration/lifecycle, all native-agent identities,
coherent database/files/journals backup, activation, migration-aware rollback and
the complete release drill remain open. No production service or database was
changed by this development work.

Privileged SQL/host operators, template0, installed label providers and trusted
client libraries remain operational trust boundaries. Cooperative locks do not
exclude unmanaged SQL writers or independently fence remote filesystem writers.
