# Restore SQL Outcome Resolution

Date: 2026-09-15. Scope: one internal F14 recovery building block. Not deployed;
not a complete installer, coherent backup or migration-aware rollback procedure.

Later on 15 September, [explicit linked retry](RELEASE_DATABASE_RESTORE_RETRY_2026-09-15.md)
extended the one-attempt boundary documented here. These original observations
remain historical evidence for SQL resolution; the complete installer stays open.

## Contract

`ReconcileDockerDatabaseRestore` still accepts a complete original restore chain.
It can now also resolve an original prepared/writer chain whose coordinator lost
the final completion. It does not regenerate `completed` or rerun `pg_restore`.

Prerequisites remain the exact host operation/intent/epoch, verified packages,
committed archive and separately receipted destination/configuration, original
tool file identity, and a demonstrably exited original writer. Both source and
destination fences and exclusive controller/runtime ownership must be held.
Source and target checks run on those exact owned SQL connections.

For incomplete attempts the writer must contain its original credential proof;
both the temporary password and ambient-file path must be absent. Orphan cleanup
remains an explicit separate API and never proves the SQL outcome by itself.
Legacy complete records remain readable; legacy writers without a proof are not
adopted for SQL resolution.

The writer contract is a verified immutable unfiltered archive passed through a
recorded pre-input process barrier to the fixed `--single-transaction` restore.
PostgreSQL documents transaction-wide success/failure and implied exit-on-error
for this option: [PostgreSQL 16 pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html).
Within the existing cooperative-fence/trusted-host boundary, after that writer
exits and other sessions/prepared transactions are excluded, recovery checks:

- `not_applied`: the original bootstrap control OID, original database properties,
  and the exact bootstrap-only object allowlist all still match.
- `applied`: the control OID differs from the original bootstrap and the database
  properties plus migration/catalog/workload checks pass under the target owner.
- Anything else remains `unknown`. A changed OID or an absent password alone is
  not enough. This does not defend against privileged out-of-band SQL mutation
  or make a non-cooperating legacy writer safe for managed release.

The result is a new immutable `resolved` phase whose predecessor is the exact
original protected writer file. It preserves that process and credential proof,
binds the outcome/OID/observation digest, and has the same file identity, canonical
JSON, size limits, private permissions and phase-specific DPAPI protection as the
existing chain. The new optional field leaves older canonical records unchanged.

Before host acknowledgement, the record chain is synchronized and read back;
source binding and target SQL are observed again. A crash after creating
`resolved` but before acknowledgement repeats live validation of that original
record. Conflicting `completed`/`resolved` files are never resolved by preference.
Corrupt or replaced terminal records never fall back to the writer chain.

`ReadDockerDatabaseRestore` accepts historical success only when the journal's
`applied` receipt matches the exact complete/resolved chain. `not_applied` does
not become `restored: true`. Neither outcome unfences traffic, deletes a target,
changes services or permits an implicit retry. The one-attempt restriction stays.

## Verification

Artifacts: `artifacts/release-restore-resolution-20260915/`.
Initial focused SQL tests: PASS, 19 scenarios, release 59.354s, race enabled.
Native Windows protected-file/process/credential tests: PASS, two runs, including
both outcomes, DPAPI purpose, broadened ACL, replaced/truncated files, mismatched
writer/credential/OID and conflicting terminal records. This is native Windows
file/process validation, not native Windows PostgreSQL execution.

- Full maintained archive/target/restore/writer/runtime selection, using the
  existing cached test image and isolated PostgreSQL 16: two `-race` runs, PASS;
  release 747.013s, database 9.286s, no skips. New SQL-resolution scenarios:
  13 cases per run; both normal and pre-ack resolution, partial terminal files,
  missing predecessors, foreign session, and catalog/bootstrap drift. The suite
  also retains real cancellation/parent-death during DDL at the restore-core layer.
- Coordinator process-death matrix: seven boundaries per run, including death
  after each SQL-resolution outcome but before journal acknowledgement. Existing
  orphan cleanup is executed in another process before live SQL reconciliation.
  A missing pre-writer record remains unknown; source data and service count
  remain unchanged and target runtime admission stays fenced.
- Full repository `go test -race -p 1 -count=1 ./...`: PASS, release 208.282s,
  Gateway 8.288s. Environment-gated SQL tests in that nonverbose run are covered
  separately by the explicit PostgreSQL selection above, not claimed as unskipped.
- `go vet -p 1 ./...`: PASS. Full Windows amd64, CGO-disabled build: PASS.
- Native Windows new-resolution file matrix: 22 cases per run, two runs, PASS;
  related original-chain, spool and credential/process tests also pass twice.
- SHA-256 of all nine edited Go source/test files matches the final snapshot.
  Existing frontend files and screenshot baselines were not edited in this block.

At 09:14 MSK the temporary PostgreSQL fixture was removed after verifying its
exact ID, unique label, cluster name, isolated network and tmpfs-only data.
All nine original containers (seven running), 13 image identities and eight
permanent volumes match the pre-test snapshot. Gateway, PostgreSQL, moderator
and OpenWebUI remain healthy; user/admin login, ComfyUI and preview return 200.
Native ComfyUI is still PID 4152 with its original 13 September start time.
No production deployment, Docker/WSL restart or repeated compaction occurred.
VHDX remains 40,940,601,344 bytes (38.13 GiB), unchanged in this block and
12.41 GiB below the pre-maintenance size. Test containers used `--rm`; no images
or permanent volumes were added. `environment-final.json`, `database-cleanup.json`
and `source-sha256.json` retain the observations.

## Remaining F14 Work

Explicit linked retry after a freshly reverified proven rollback is still absent.
Missing writer evidence or damaged immutable records still require an explicit
recovery policy, not deletion or inference from a plausible catalog. The full
executable install plan/coordinator, other component/native-agent identities,
coherent database/files/executor-journal backup, activation, migration-aware
rollback and whole-release failure-injection drill/CI remain open.
