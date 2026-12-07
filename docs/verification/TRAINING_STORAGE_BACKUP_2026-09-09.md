# Training Storage Journal Backup - 2026-09-09

Local F11 backup/restore stage. No production container, installed agent,
ComfyUI process, GPU worker or user media was changed.

## Contract

Training ZIP v2 declares `cleanup_journal_version=1` and includes the host's
`.storage-cleanup/*.json` results and permanent `*.closed` IDs alongside LoRA
artifacts and completed training records. An empty journal is explicit through
the version marker. Cache/model payloads and temporary partial writes remain
excluded. Source journal files are never modified by export.

The existing strict receipt readers validate schemas, IDs, sizes and outcome
contracts. A result and closed marker sharing an ID must share the request hash.
Links, directories, unknown filenames and malformed records fail export. The
journal is bounded to 65,536 directory entries and 64 MiB of normalized records;
individual results are limited to 1 MiB and closed markers to 1 KiB. Limits fail
explicitly rather than truncate the snapshot or omit old operation IDs.

The standalone CLI reads the journal before export and again after the ZIP is
closed. Creation, update and pruning during export fail the operation; the CLI
removes the failed archive. This detects concurrent agent mutations, but is not
a distributed database/host transaction or protection against hostile host
filesystem writers. Cleanup should be paused for a consistent backup window.

Restore checks the version marker, manifest hashes, entry names, per-record and
aggregate limits, then validates the journal inside staging before publication.
Existing destinations are never overwritten. A restored running record is read
as unconfirmed; a completed receipt returns its saved evidence; a retained closed
ID returns an expired-result error and cannot execute deletion again. Fencing an
interrupted/expired operation preserves uncertainty instead of inventing bytes.

Legacy v1 archives remain readable, with an explicit warning and no journal
claim. New backup orchestration refuses a CLI that does not produce v2 with a
supported journal. The restore report records `CleanupJournalIncluded`; this
does not imply executor continuity or permission to release a GPU admission gate.

## Verification

- Full training-agent package and backup CLI package passed on Linux.
- Addressed backup/storage race tests passed.
- All backup tests passed natively on Windows three times.
  The symlink subcase was skipped on Windows because creating a symlink requires
  an unavailable privilege; its Linux counterpart passed.
- Actual Windows CLI plus real backup/restore PowerShell orchestration passed
  with Docker and HTTP replaced by strict test doubles; no service was contacted.
- Cases include completed/running/expired round trips, rebuilt-cache preservation
  after replay/fence, create/update/prune during export, corrupted/wrong-ID and
  conflicting journals, links, unknown entries, oversized records, partial writes,
  empty journals and legacy archives. Malformed restored payloads are rejected
  even when their manifest SHA-256 is correct; failed staging is removed.

Full `go test -p 1 -count=1 ./...` passed without `TEST_DATABASE_URL`; database
integration tests were skipped. Addressed `go vet` passed for training-agent and
the backup CLI. No PostgreSQL schema or Store implementation changed in this
stage. `git diff --check` passed after the documentation update.

## Recovery Boundary

A backup is older than operations executed after it. Do not overwrite a current
host journal with an older archive or pair arbitrary database dumps and ZIPs.
Real cutover requires pausing cleanup admission, retaining the original agent's
latest journal and reconciling unresolved requests against that host before any
gate is released. Legacy archives cannot establish missing operation outcomes.
Automatic journal merging, physical host identity and force-unlock are not added.
Restore drill still never dispatches or fences operations on a real executor.

Comfy inventory/protected references, selected retry, the storage workspace,
browser acceptance and rollout remain open in F11/D09.
