# Explicit Linked Restore Retry

Date: 2026-09-15. Scope: internal F14 database recovery APIs, not a deployed or
complete release installer. Earlier SQL-resolution evidence remains in
[the preceding protocol](RELEASE_DATABASE_RESTORE_RESOLUTION_2026-09-15.md).

## Contract

`ReadDockerDatabaseRestoreOutcome` returns the latest terminal attempt's exact
historical outcome, attempt hash, database-target hash, archive hash and protected
evidence digest. It validates the complete immutable ancestry. The receipt is
not a live check or permission to activate traffic.

`RetryDockerDatabase` takes that exact receipt explicitly. Before dispatch:

- The receipt must match the latest `not_applied` host observation, and there
  must be no pending host effect. An applied/unknown result or stale receipt is
  rejected. A generic journal observation without the original protected
  SQL-resolution chain is insufficient.
- Source and destination retain the exact operation/epoch, committed archive,
  target creation/configuration receipt, active fences and exclusive ownership.
- The original writer must demonstrably have exited. The destination must still
  be the original bootstrap-only database, with its original control OID and
  database properties, no other sessions or prepared transactions. Its fresh
  outcome digest must equal the predecessor's recorded rollback observation.
- Source package/catalog/workload and selected-service bindings are checked.
  The existing immutable archive spool, fixed single-transaction invocation and
  recorded pre-input barrier are reused, not bypassed.

The caller may explicitly supply different restore timeout or trusted client
options. The current client file/hash/identity, PostgreSQL major version and
private environment are verified again. Archive options, destination, operation
and epoch cannot be changed through retry.

The attempt hash includes the current base binding plus the immediately preceding
attempt and exact protected rollback receipt. A new host intent precedes separate
prepared/writer/terminal files and its own temporary credential. The predecessor
is checked again under SQL ownership immediately before archive bytes can flow.
No predecessor file or database is deleted/recreated by retry.

Two optional predecessor fields preserve canonical compatibility with old
first-attempt records. Every retry phase retains file identity, owner-private
permissions, bounded/canonical JSON and phase-specific DPAPI protection. Iterative
validation walks the entire ancestry, checking journal order, identical database
lineage and exact predecessor receipts. It rejects forks, duplicate attempt
targets, successors after applied/unknown, missing/replaced/partial ancestors and
conflicting terminal phases. A valid latest record cannot hide a damaged ancestor.

The ordinary `RestoreDockerDatabase` remains first-attempt-only. Repeating the
same approval cannot produce a second retry, including after another coordinator
has already resolved the new attempt as not applied. A new exact outcome receipt
is required for each explicit successor.

## Recovery

Historical restore/outcome reads, SQL reconciliation and orphan-credential cleanup
now select the latest attempt and require its exact restore options. They never
fall back to an older successful-looking record. A retry that commits but loses
its response uses the same separate SQL-resolution mechanism as the first attempt.
Orphan cleanup removes only that attempt's proven original password after its
writer exits. All predecessor records remain intact.

Missing pre-writer evidence and damaged immutable material still fail closed.
Neither retry nor reconciliation removes fences, changes routing/services,
authorizes a migration, or makes database-only backup coherent with files and
executor journals. The cooperative-fence/trusted-host boundary still applies.

## Verification

Artifacts: `artifacts/release-restore-retry-20260915/`.
The initial focused PostgreSQL/race run passed in 184.837s: 14 real coordinator
process-death boundaries (first attempt and retry), the initial retry matrix,
four sequential attempts, and protected ancestry checks. The final suite also
includes a newly verified client path and explicit rejection of unknown/applied
or journal-only rollback evidence.

Final verification:

- Full maintained PostgreSQL archive/target/restore/retry selection: two race
  runs, PASS, release 1138.417s and database 9.314s, zero skips. This includes
  15 retry cases per run, three proof-required refusal cases, four sequential
  attempts, and 14 first/retry coordinator-death boundaries. Both new-client
  runs and all six proof-required case passes were separately checked in the log.
- Native Windows protected restore/credential/ancestry selection: two runs,
  PASS, no failures or skips. New ancestry/unlinked-history matrices contain
  ten cases per run; earlier DPAPI, ACL, file identity, spool, credential and
  process checks also pass twice.
- Full repository `go test -race -p 1 -count=1 ./...`: PASS, release 306.338s,
  Gateway 8.143s. The nonverbose general run has environment-gated SQL tests;
  the explicit PostgreSQL selection above supplies the SQL evidence.
- Full `go vet -p 1 ./...` and Windows amd64/CGO-disabled build: PASS.
- SHA-256 of the ten edited Go source/test files and maintained test script
  matches `source-sha256.json`. No frontend files or visual baselines changed.

SQL/process tests use a real isolated PostgreSQL 16 and real pg_restore;
selected-service observations use the existing Docker observer fixture. They
are not a complete real-Docker release drill. Native Windows tests verify
protected files/process behavior, not native Windows SQL.

The maintained archive test selection includes the new tests. Its per-package
timeout is now bounded at 30 minutes for two race-enabled runs of the expanded
suite; no failure condition or assertion was relaxed.

At 10:00 MSK the temporary PostgreSQL container had been removed after verifying
its exact ID, unique label, cluster name, isolated network and tmpfs-only data.
All nine original containers (seven running), 13 image identities and eight
permanent volumes matched the initial snapshot. Gateway/PostgreSQL/moderator/
OpenWebUI remained healthy; user/admin login, ComfyUI and preview returned 200.
Native ComfyUI remained PID 4152 with its original 13 September start time.
VHDX was unchanged at 40,940,601,344 bytes (38.13 GiB), still 12.41 GiB below
the pre-maintenance size. No new images/volumes, production deployment,
Docker/WSL restart or repeated compaction occurred. See `environment-final.json`,
`database-cleanup.json` and `verification-summary.json` in the artifact directory.

## Remaining F14 Work

The executable install plan and integrated coordinator, other components and
native-agent identity/lifecycle, coherent database/files/executor-journal backup,
activation, migration-aware rollback and whole-release failure-injection drill/CI
remain open. This API does not solve missing pre-writer evidence by guessing or
turn the legacy git updater into a managed installer. No production deployment
or rollout approval for a specific package is implied.
