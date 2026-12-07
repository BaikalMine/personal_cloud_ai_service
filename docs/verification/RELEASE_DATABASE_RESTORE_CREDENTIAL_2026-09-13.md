# Restore Credential Cleanup

Date: 2026-09-13. F14 remains in progress.

## Implemented Boundary

The one-shot restore writer now stores the original temporary pgpass file's
identity, byte length and SHA-256 inside its protected writer record. Immediately
before that record is committed, the file is rechecked against both its original
proof and the exact protected target configuration. The input barrier does not
open if either identity or content changed. Completion retains the same proof.

The additive, omitted-when-absent field preserves canonical decoding of old
records. Old completed receipts are still readable; records without a proof
cannot authorize credential cleanup. The password and its digest are not added
to the public host journal. Windows uses the existing phase-bound DPAPI/ACL
protection; Linux uses the existing owner-only file boundary, not encryption.

`CleanupDockerDatabaseRestorePassword` requires the exact pending restore intent
and original material/record chain. It proves that the recorded writer exited,
refuses an unexpected ambient file, revalidates the chain and removes only the
matching private password file. The directory is synchronized even when a prior
cleanup already removed the file. Uncertain process observation, modified files,
replacement inodes/file IDs, hard links and broad permissions are rejected.

Cleanup does not connect to SQL, signal any process, stop a service, acknowledge
the restore, remove a runtime fence or allow another restore attempt. The host
journal bytes and complete snapshot remain unchanged. The original restore
intent covers the temporary credential's lifecycle and stays pending.

This is not secure erasure, revocation of a database password or recovery of the
SQL outcome. An interrupted attempt before the writer/proof record, a partially
written proof and old records lacking the proof still require future handling.
SQL-only outcome reconciliation, proven rollback/retry, coherent file/database
backup, installation, activation and full release/rollback acceptance remain open.

## Verification

- File-only fixtures use a real helper child on Linux/Windows, not a fake process
  exit. Every cleanup case first verifies refusal while the recorded child lives.
- The matrix covers original/absent credentials, replacement with identical
  bytes, content changes, truncation, directories, ambient files, missing or
  replaced/partial writer records, missing preparation, old records, changed
  options, cancellation, already observed intent, unknown process platform,
  broad permissions and hard links. Cleanup is called twice after journal reopen.
- Cross-phase tests reject missing or changed credential proofs in completion.
- Real PostgreSQL cases replace/change pgpass before the archive barrier. Crash
  cases terminate the coordinator before input and after SQL commit; a separate
  cleanup process then exits without defers. Reopen/repeat must leave SQL unknown,
  preserve source data and service state, keep runtime fenced and prohibit retry.
- The first file test incorrectly compared the in-memory event cache before and
  after replay. It failed because replay refreshes the owner event. The assertion
  now compares actual journal bytes plus the entire snapshot; production journal
  code was not changed or weakened. That initial interrupted run is not a pass.
- Corrected focused Linux `-race -count=2` credential tests passed in 163.279s.
- The first native Windows gate rejected the test's second handle reading the
  exclusively locked journal. The assertion now uses the existing owner-handle
  history reader, preserving Windows locking and the byte-for-byte assertion.
  This failed gate is not counted as acceptance; production code was unchanged.
- The maintained PostgreSQL gate passed with `-race -count=2`: release 544.176s,
  database 9.069s. This includes both added pre-input credential substitutions
  and cleanup-process crashes before SQL input and after commit. The gate's
  overall deadline grew from 8m to 12m for the additional file matrix; individual
  attempt deadlines and two race repetitions are unchanged.
- The final native Windows gate passed, including credential cleanup, existing
  DPAPI/ACL/Job Object checks and the actual Docker Engine scenario (24.30s).
- `go vet ./...`, Windows/amd64 `go build -p 1 ./...`, gofmt on all nine changed
  Go files, both PowerShell AST checks and `git diff --check` passed.
- The general `go test -race -p 1 -count=1 ./...` passed (release 151.022s)
  without live SQL/Engine configuration; the real integrations are covered by
  the separate gates above. PostgreSQL ran before the final test-only switch to
  the owner-handle journal reader; native Windows and the general race run use
  that final helper.
- All started checks finished. No release gate containers, images or networks
  remain under either gate's fixture label. Subsequent Docker storage cleanup
  was separately requested by the user and is recorded in
  [the maintenance report](DOCKER_STORAGE_CLEANUP_2026-09-13.md).

No production deployment is performed by this change.
