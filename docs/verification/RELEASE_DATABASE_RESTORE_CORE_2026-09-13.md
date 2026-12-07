# Prepared Database Restore Core

Status: locally verified restore primitives, not a production restore workflow.
F14 and the full installation/rollback coordinator remain open.

## Implemented Boundary

- `database.BootstrapRuntimeRestore` verifies the exact target identity on its
  dedicated SQL session and rejects the source's system identifier/database OID
  pair even when the caller supplies different names or network addresses.
- A fresh target must not contain application objects. A live runtime lease or
  another controller prevents bootstrap. The persistent control table is created
  and made active in one transaction under both exclusive advisory locks.
- Bootstrap uses migration 93's existing SQL without changing its checksum or
  creating an application migration catalog. Closing or losing the controller
  never clears the stored fence. The existing resume API can reacquire it.
- An archive's committed private metadata, file identity, byte count and SHA-256
  are checked before the copy is passed to a client. The whole copy is verified
  before any restore command can execute; it is not a hash-while-restoring pipe.
- Linux unlinks the private spool while its file handle remains open. Windows
  uses a non-inherited, delete-on-close handle without write sharing. Replacing
  the original archive pathname after verification cannot change the copy.
- The fixed `pg_restore` invocation uses `--clean --if-exists
  --single-transaction --no-password` and a generated database name. It does not
  use `--create`, parallel jobs, a shell, a credential URL or an archive pathname.
  The tool's explicit path/hash and file identity are checked around execution.
- Only a pipe is inherited as stdin. The archive/spool handle stays in the
  coordinator. Client stdout/stderr go to the null device, never a public error
  or an unbounded buffer. A deadline and synchronous process wait bound the run.

## Process Lifetime

Windows creates the client with `PROC_THREAD_ATTRIBUTE_JOB_LIST`, placing it in
a private kill-on-last-handle-close Job Object before its first thread executes.
Only explicit stdin/null handles are inherited; the Job Object handle is not.
There is no create-then-assign interval and no change to the enclosing app's job.
The implementation requires Windows 10/Server 2016 or later and fails closed when
the kernel cannot establish the requested process attributes.

Linux sets `Pdeathsig=SIGKILL` and retains the creating OS thread until the client
has exited. Set-ID executables and executables with file capabilities are
rejected because credential-changing exec can clear that signal. The Linux
contract is specifically the trusted single-process PostgreSQL client, not a
general process-tree containment API. Other operating systems are unsupported.

The mechanisms follow the [Windows process-attribute contract](https://learn.microsoft.com/en-us/windows/desktop/api/processthreadsapi/nf-processthreadsapi-updateprocthreadattribute),
the [atomic job assignment explanation](https://devblogs.microsoft.com/oldnewthing/20230209-00/?p=107812),
the [Go Linux fork/exec implementation](https://go.dev/src/syscall/exec_linux.go)
and the [Linux parent-death signal contract](https://man7.org/linux/man-pages/man2/PR_SET_PDEATHSIG.2const.html).

## SQL Atomicity

The bootstrap control table remains active before restore. PostgreSQL replaces
it within the same transaction as the restored data and catalog. The archive's
source fence carries the same operation, epoch, manifests and token hash, so the
dedicated controller can verify its authority after table replacement.

A successful restore changes the bootstrap relation OID and restores the source
catalog/data while admission remains closed. A failed or cancelled transaction
leaves the original bootstrap relation and no partially restored witness table.
The [PostgreSQL 16 client contract](https://www.postgresql.org/docs/16/app-pgrestore.html)
documents single-transaction behavior and its incompatibility with parallel jobs.

These observations are evidence for a future coordinator, not permission to
automatically retry an uncertain host-journal intent. PostgreSQL may still be
finishing an in-flight statement after its client dies. SQL observation must
settle that transaction before an outcome can be acknowledged.

## Local Evidence

The focused Linux gate passed twice with `-race` against a real PostgreSQL 16
server and actual `pg_dump`/`pg_restore` executables:

- release package: 27.315 seconds;
- database package: 9.160 seconds.

Coverage includes successful restoration of a private witness and migration
catalog, a truncated archive, cancellation while DDL waits on a relation lock,
forced parent death during the same real SQL operation, durable admission
blocking before/after restore, original data/fence preservation, rejection of
nonempty or aliased targets, controller loss, private spool isolation, and
nonblocking handling of large client diagnostics. Linux pidfds and native
Windows process handles prove child exit without relying on PID disappearance.

Native Windows writer/spool checks also passed twice. The Windows gate covers
real Job Objects, environment/argument handling and filesystem sharing/cleanup;
it does not claim a native Windows PostgreSQL-client integration run.

The maintained gates now include these tests:

```powershell
.\scripts\test-release-archive.ps1 -DockerEndpoint npipe:////./pipe/dockerDesktopLinuxEngine -BuildImage golang:1.26.6-alpine
.\scripts\test-release-runtime.ps1 -DockerEndpoint npipe:////./pipe/dockerDesktopLinuxEngine -BuildImage golang:1.26.6-alpine
```

Both maintained scripts completed successfully after the final code changes.
The combined archive/restore gate passed twice with `-race` in 119.585 seconds
for release and 9.042 seconds for the bootstrap database tests. This also reran
the existing archive snapshot, crash, TLS and protected-metadata checks.
The native gate passed the new process/spool checks and the existing host
journal, DPAPI/ACL, recovery and actual Docker Engine checks (27.92 seconds for
the actual-Engine test). Each script completed its owned-fixture cleanup.

Final regression checks after all Go changes also passed:

- all release tests, twice with `-race`: 286.225 seconds;
- all database tests, twice with `-race`: 134.829 seconds;
- all release-tool CLI tests, twice with `-race`: 1.037 seconds;
- repository-wide `go vet ./...`;
- repository-wide Windows/amd64 `CGO_ENABLED=0 go build -p 1 ./...`;
- read-only `gofmt -l` for the 17 Go files in this increment and `git diff --check`.

The manual PostgreSQL fixture used the pinned 16.14 image, no published ports,
no persistent mounts and a tmpfs database directory. After the final tests its
full ID, ownership label and isolation settings were verified before removal;
the subsequent ownership-label inventory was empty. The standalone gate's
container and image inventories were also empty. No test process remains active.

## Still Required

No production restore command or new host-journal restore effect is exposed by
this increment. The integration fixture explicitly creates its disposable
target; target creation is not yet an accepted coordinator action.

Remaining work includes a durable target-creation/configuration receipt,
source/target role and database-attribute checks, a protected target recovery
lineage, restore-attempt owner identity and crash reconciliation, a coherent
database/files backup, all native-agent lifecycle bindings, candidate validation,
activation, rollback and the full release drill. Bootstrap's low-level caller
must establish target ownership; it must not adopt an arbitrary preexisting DB.

The source SQL superusers and trusted client installation/dynamic libraries
remain operational trust boundaries. An archive may contain executable SQL;
hash validation is not a sandbox for untrusted source database administrators.
The spool is private temporary data, not a new durable backup or power-loss
recovery record. Neither original services nor production databases were changed.
