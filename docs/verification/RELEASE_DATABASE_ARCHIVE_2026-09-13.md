# F14 Original Database Archive - 2026-09-13

Status: implemented the original PostgreSQL archive stage and its private
completion recovery. This is not a coherent database/files/journals backup,
a prepared production restore target or an installation approval. F14 is open.

## Runtime Boundary

`HostJournal.ArchiveDockerDatabase` requires the original committed Docker plan,
database configuration and recovery token, an acknowledged selected Gateway stop,
and the physically bound original DB controller. It checks that the selected
container is still stopped and unchanged. Another cooperating SQL runtime prevents
the exclusive connection lock and therefore prevents dump dispatch.

Both packages are verified again. The existing schema/workload preflight runs
inside `WithQuiescentConnection`, on the exact controller connection. A read-only
repeatable-read transaction on that connection then exports its snapshot. The
actual `pg_dump --format=custom --snapshot=... --no-password` runs before that
transaction ends. A successful child exit, successful transaction completion,
unchanged package/configuration/tool evidence and retained controller exclusion
are prerequisites for the protected completion record.

The PostgreSQL [snapshot synchronization contract](https://www.postgresql.org/docs/16/functions-admin.html#FUNCTIONS-SNAPSHOT-SYNCHRONIZATION)
keeps an exported snapshot available only while its exporting transaction exists.
The [pg_dump snapshot option](https://www.postgresql.org/docs/16/app-pgdump.html)
imports that view into the dump connection. This code does not replace PostgreSQL's
archive implementation with a custom SQL serializer.

The connection lock excludes cooperating Gateway/worker database sessions, not
privileged external SQL clients, independently writing agents, arbitrary Docker
administrators or remote file writers. Those actors must be excluded by the
eventual operation-wide plan. Sequence state and files are not made transactional
by exporting a SQL snapshot. This API cannot acknowledge the full `backup` stage.

## Tool And Credential Handling

The caller supplies an absolute canonical executable path and independently
trusted SHA-256. Symlinks, changed identity/content and executables over 128 MiB
are refused. The tool is hashed before and after execution, and its reported
PostgreSQL major must match the original server. There is no PATH lookup or
download at runtime. The tool's installation, shared libraries and privileged
host users remain part of the operator-controlled trust boundary.

Only explicit child environment entries are passed. No parent `PG*`, PATH or
loader override is inherited. Host, port, database, user, TLS mode, timeout and
TLS files come from the original protected configuration. GSS encryption is
disabled so it cannot replace the selected TLS behavior. Unselected service,
client-certificate, root and CRL files point to a deliberately absent private
path; its absence is checked before and after the dump. Windows receives its
system directory and starts the client without a visible console.

A newly created owner-only `pgpass` file supplies the password, never a command
argument or child output. Colons and backslashes are escaped. Newlines and
wildcard host/database/user fields that cannot be represented unambiguously
are refused before an archive intent. The file is removed only after checking
its original identity/content. Errors and public journal entries contain no
connection string, password, database name or raw client diagnostics.

The binary archive itself is private but **not encrypted**. It contains sensitive
application data. Windows encrypts its completion metadata with current-user
DPAPI and applies restrictive file ACLs; Linux checks owner-only permissions.
An abrupt crash before cleanup can retain a private plaintext `pgpass` alongside
unconfirmed output. Reconciliation does not silently delete that material or
pretend the incomplete attempt succeeded. Explicit abandoned-attempt handling
is still required in the integrated driver.

## Persistence And Recovery

`archive_database` is a separate journal effect from the full coherent `backup`
effect. Its target binds the original plan, epoch, tool and bounded options.
Output is created exclusively inside the original private host directory. The
archive bound is 1 KiB to 1 TiB; the operation deadline is 5 seconds to 6 hours.
Archive hashing checks context cancellation as well as byte limits.

An os/exec pipe separates the child from the archive descriptor: only the owning
coordinator writes the archive file. A child orphaned by coordinator exit cannot
keep that file open for writing. File/directory sync and a complete protected
metadata file precede host acknowledgement. Metadata binds installation, journal,
root and original metadata/archive identities, archive bytes/hash, source database,
configuration receipt, controller epoch, tool identity and preflight digest.

`ReadDockerDatabaseArchive` checks the committed receipt and every archive byte.
It returns historical evidence only, with `coherent_backup=false` and
`restore_tested=false`. Missing, replaced, copied or changed material is refused.
There is no overwrite, second target with different options or implicit rotation.

`ReconcileDockerDatabaseArchive` reclaims no new database and executes no client
tool or service mutation. It requires the original active controller, database
exclusion and unchanged stopped Gateway. Complete absence can be acknowledged
without a retry. A complete original protected record can be synced and
acknowledged. A dump with no completion record remains unknown, even if it has
a `PGDMP` header or happens to be restorable. It is never automatically rerun,
adopted as a valid archive or used to unfence admission.

## Verification

- The final standalone archive script passed its complete two-pass race gate in
  83.127s, including the final post-dump guards and escaped-credential case.
  The archive restores into a newly created isolated database with its migration
  catalog and active fence. A deliberately unmanaged update after snapshot export
  is absent from restored data, proving the exported view is actually imported.
- The same gate includes real child exits
  before output creation, during actual pg_dump output, after its successful exit,
  after protected completion but before journal acknowledgement, and after the
  acknowledgement. Original bytes survive recovery and the orphaned dump loses
  its database connection. Process-crash cases passed in 11.18s and 11.04s.
- Actual Go/libpq clients passed require, verify-ca, verify-full and mutual TLS
  through an owned PostgreSQL TLS protocol proxy in both final passes (6.06s,
  6.00s). These real client/process tests run in the isolated Linux test image.
- Coverage also includes wrong tool hash, changed catalog/configuration/container,
  another open runtime, byte overflow, invalid snapshot, controller loss, wrong
  password, partial output, changed package bytes and an unexpected ambient file.
  A separate actual role/password case covers colon, backslash and quote escaping.
- Private-file tests cover original identity, receipt mismatch, cancellation,
  partial metadata, retained credentials and changed archive content. Windows
  DPAPI/ACL and Linux permission tests are separate from real pg_dump execution.
- The final native Windows gate passed: private archive context cases (3.75s),
  DPAPI/broad-ACL refusal for archive, metadata and password files (1.10s), and
  actual Docker Engine selected-stop/nonquiescent-archive refusal (26.21s).
  Existing native host-journal, plan and recovery gates remained green.
- Repository-wide `go vet ./...` passed, and all three modified/new PowerShell
  test scripts passed parser validation.
- The final two-pass race run across entire packages also passed:
  `internal/release` (248.690s, with the real PostgreSQL client tools),
  `internal/database` (110.040s) and `cmd/release-tool` (1.029s).
  Windows amd64 `CGO_ENABLED=0 go build -p 1 ./...` passed; `gofmt -l` was empty
  for all fourteen changed Go files, and `git diff --check` passed.
- The final repository-wide `go test -p 1 -count=1 -timeout=12m ./...` passed
  with the PostgreSQL fixture and FFmpeg-capable image: database (51.957s),
  Gateway (113.761s), release (61.813s), store (42.042s), media and agent packages.
  The real pg_dump scenarios use the separate client-equipped gates above;
  the media image does not pretend to supply those binaries.

`scripts/test-release-archive.ps1` supplies the real client binaries and owns its
isolated SCRAM PostgreSQL fixture and test image. It uses no published database
ports or persistent database volume, and cleans resources by verified random
ownership label and full ID. The first manual image run failed before tests
because GOPATH did not point at the mounted module cache; the Dockerfile now
sets it explicitly.

The general test script invokes this gate. Its existing Windows-only native
Docker/DPAPI gate is now conditional on Windows, rather than being called by the
Linux CI runner. That does not claim native Windows coverage on Linux or a hosted
CI success. Existing workflow and UI screenshot commands are retained.

After every test process had terminated, the remaining manually created
PostgreSQL fixture was re-inspected by full ID and ownership label: network
`none`, no published ports, no persistent mounts and tmpfs-only database data.
It was removed and its label inventory was empty. The standalone script's
random-label container and image inventories were also empty after cleanup.

## Still Required

The original preparation scope remains `docker_gateway_preparation_v1`. The
managed driver still needs complete selected-component/native-writer obligations,
one coherent database/files/journal window, original and restored DB lineage,
restore credentials and creation attributes, cluster-global roles/tablespaces,
validated restore, candidate lifecycle, migration, activation and the full failure
drill. A database dump alone does not provide those guarantees. No production
service, installed agent, ComfyUI or OpenWebUI process was changed.
