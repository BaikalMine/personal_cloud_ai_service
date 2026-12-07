# Journaled Database Restore Attempt

Date: 2026-09-13. Scope: F14 database restore, not complete release installation.
Status: execution and complete-record recovery verified locally. Not deployed.

Historical scope: the incomplete-writer recovery limitations below were extended
by [credential cleanup](RELEASE_DATABASE_RESTORE_CREDENTIAL_2026-09-13.md) and
[live SQL resolution](RELEASE_DATABASE_RESTORE_RESOLUTION_2026-09-15.md).
The original verification results are retained; explicit retry and full F14
installation remain open.

## Execution

The internal `RestoreDockerDatabase` API binds one attempt to the original host
operation, epoch, committed archive options, receipted target creation and exact
pg_restore options. It requires the original active source controller, selected
Gateway stop, verified packages, archive/configuration records, target database
identity, active target fence and exclusive target controller/runtime locks.

Before intent or client execution, the target must contain only its receipted
bootstrap objects. `VerifyRuntimeRestoreBootstrap` permits the control table,
its primary index and its row/array types; it rejects other schemas, relations,
functions, types, indexes, policies and other non-bootstrap objects. Other target
sessions and prepared transactions prevent execution. Source migration/catalog
and workload checks must pass. No unreceipted target is adopted, and no previous
restore attempt is repeated.

The archive is fully copied and hashed into the existing private immutable spool
before dispatch. One `restore_database` intent precedes all attempt records and
temporary credentials. Three exclusive, immutable files form the record chain:

1. `prepared`: operation/intent identity, epoch, target receipt, archive options,
   restore options and executable file identity.
2. `writer`: the exact preceding protected-file digest and actual child identity,
   persisted and synchronized by the input-barrier callback before archive bytes.
3. `completed`: the writer record digest, same child identity, resulting control
   table OID and canonical migration/workload observation digest, after successful
   single-transaction pg_restore, child exit, credential removal and SQL checks.

Every phase is bound to installation, operation, directory, journal, its own file
identity and phase-specific protection purpose. Windows uses DPAPI and private
ACLs; Linux uses owner-only material. Canonical JSON, bounded reads, original file
identity, current archive/target/configuration bindings and predecessor digests
are checked on readback. Files and their directory are synced before proceeding.

The receipt exposes hashes and `restored: true`, with `coherent_backup: false`.
It does not expose database credentials or grant activation/migration permission.
`ReadDockerDatabaseRestore` checks historical records and the committed journal
receipt; it is not a live database inspection.

## Recovery Boundary

`ReconcileDockerDatabaseRestore` accepts only the original complete record chain.
It proves the recorded writer exited, revalidates its tool, reacquires matching
source/target ownership and checks fences, target session exclusion, properties,
result OID and migration/workload observation. It synchronizes and rereads the
original files, then acknowledges the existing intent without running pg_restore.

Missing, partial, replaced or inconsistent records remain unknown. This includes
a real committed restore whose coordinator died before writing `completed`.
A changed bootstrap OID alone does not prove an acceptable result. No attempt is retried,
even after cancellation or an apparent rollback; no target or partial record is
deleted or reconstructed. Explicit SQL-only reconciliation without the final
record, safe orphan-credential cleanup, proven-rollback retry, broader backup,
installation, activation and migration-aware rollback remain open. F14 and the
overall roadmap remain open.

## Verification

- File-chain checks: two Linux `-race` runs, PASS, 52.965s. Reopen, each missing
  phase, replaced writer, truncation, noncanonical append, wrong receipt,
  unexpected password/ambient files, missing archive/target and cancellation.
- Maintained `scripts/test-release-archive.ps1`: PASS, two `-race` runs;
  release 330.949s, database 9.233s. Real PostgreSQL 16 archive/restore, nine attempt
  scenarios, bootstrap object rejection, old archive/target/TLS regressions and
  all five separate-process crash boundaries passed. The package timeout was
  increased from five to eight minutes for the larger suite; new individual
  execution contexts remain bounded.
- Separate-process tests exit with code 77 without defers before writer startup,
  after writer recording, after SQL completion, after complete recording and
  after acknowledgement. Only complete records can recover success. Crash tests
  check whether restored data exists and runtime remains fenced; combined tests also
  verify restored values, unchanged source data and selected-service count.
- `scripts/test-release-runtime.ps1`: PASS on native Windows. All three new
  phases pass DPAPI purpose and ACL refusal tests (2.72s); file-chain checks pass
  (12.15s), and existing process/Job Object/journal/Engine gates remain green.
  The real Engine scenario took 26.80s and touched only its selected fixture.
- After qualifying session-check functions with `pg_catalog`, all new real SQL
  attempt/bootstrap/process tests were repeated twice with `-race`: PASS, 83.353s.
- Whole-project `go test -race -p 1 -count=1 ./...`: PASS in the isolated
  `ai-gateway-thumbnail-tests:20260907` image with media dependencies. This run
  supplied no database URL or Engine; SQL and native integration evidence is
  listed separately above. The release package took 65.743s.
- `go vet ./...`, Windows/amd64 `CGO_ENABLED=0 go build -p 1 ./...`, PowerShell AST
  parsing of the maintained gates and `git diff --check`: PASS. `gofmt -l` on all
  11 changed Go files returned no paths. No dependencies were changed.
- Both maintained gate scripts completed cleanup. Archive fixture label
  `f46e0d024588486baa58e3d6` has empty container/image inventories. The final focused
  fixture `3275071f60ee44bf9f56c9e9` used a network-none, tmpfs-only database with
  no mounts or published ports; its full ID and label were verified before
  removal, and its container inventory is empty. All test/build sessions ended.

SQL restoration used Linux PostgreSQL clients. Native Windows tests cover file
protection, process behavior and Engine integration, not native Windows pg_restore.
No real GPU work or production installation was performed. Production, ComfyUI
and OpenWebUI were not changed.
