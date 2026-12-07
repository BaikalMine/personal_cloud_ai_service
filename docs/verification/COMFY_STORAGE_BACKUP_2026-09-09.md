# Paired ComfyUI Storage Backup

F11 paired-journal backup stage, locally verified on 2026-09-09. This is not
permission to enable production cleanup. The previous automatic-retention stage
is verified separately; F11/D09 and the full product/redesign goal remain open.

## Implemented Design

- The guard exposes authenticated read-only `GET /ai-gateway/storage/backup`.
  It captures the SQLite storage identity, held/closed windows and GPU completion
  receipts in a logical snapshot. It does not pause ComfyUI, acquire a storage
  hold, admit GPU work or delete files.
- `ComfyStorageExecutor.ExportBackup` holds the existing interprocess journal
  lock while reading JSON receipts and writing a ZIP. It captures the guard
  before/after writing and rejects a changed snapshot. Cross-journal checks
  require receipts to match closed windows and every held window to match the
  retained pending operation. Missing executor journals are not initialized.
- The ZIP contains `executor/identity.json`, optional `executor/pending.json`,
  `executor/receipts/<id>.json`, `guard/snapshot.json` and `manifest.json`.
  Every data file has its length and SHA-256 in the manifest. JSON schemas,
  duplicate fields, entry names and data sizes are bounded and checked.
- `RestoreComfyStorageBackup` creates a new isolated directory. A shared embedded
  standard-library Python helper reconstructs and verifies `guard/receipts.sqlite`.
  Windows/Linux publication refuses to replace an existing destination, including
  an empty directory. It never replaces the installed journals.
- Original executor/root/guard bindings remain unchanged. A restored pending
  operation is not declared complete, and a held guard window remains held.
  Restoring an archive is not proof that the original executor has stopped or
  that no later operations exist. Live rebind/activation is not performed.
  The executor also receives a persistent `RESTORE_BLOCKED` marker. The SQLite
  database receives `isolated_restore_blocked`; every guard receipt connection
  rejects it, and configuration fails closed even with storage disabled.
- `cmd/comfy-storage-backup` provides `-mode export -config ... -archive ...`
  and `-mode restore -archive ... -destination ... -python <absolute executable>`.
  Export creates an exclusive archive and removes its own failed output. It does
  not invoke the update controller. Reports contain counts/hashes, not GPU tokens.
- Backup-set manifest v3 assigns the ComfyUI ZIP independently from the training
  ZIP. Missing update configuration fails before Docker calls; explicit skip is
  recorded as `skipped_incomplete`, and a read config without storage is recorded
  as `not_configured`. Existing v1/v2 restore remains supported.
- Restore reports counts and `LiveRecoveryAuthorized=false`. It rejects a dump
  containing ComfyUI storage operations without the paired archive. SQLite is
  restored before any drill service starts, and never attached to live ComfyUI.
- A published closed receipt supersedes leftover pending intent in read-only
  host status. Status verifies the request/executor/guard identities and current
  guard journal; the next write operation removes only that redundant intent.
  This prevents a crash after receipt publication from permanently blocking the
  Gateway pre-dispatch check. Backup retains both records without inventing
  completion or unlinking anything.

The logical snapshot includes completion credentials required to replay existing
GPU receipts. Archives must remain private. No API keys from agent configuration
are copied into the manifest or printed in reports.

## Verification

- All 71 Python guard/storage/backup tests passed on Linux, including private
  endpoint authentication, query rejection, snapshots during an accepted upload,
  preserved held/closed windows and GPU completion credentials. The seven new
  SQLite backup tests also passed natively on Windows.
- Go roundtrips cover empty/completed/expired/pending/held/unreceived journals,
  lock exclusion during ZIP output, changed/unavailable guard, writer failure,
  missing identity/lock without initialization, semantic archive tampering,
  oversized records, traversal, duplicate JSON and no-replace publication.
- The existing real Python guard protocol fixture now exports its actual SQLite
  database through the private HTTP route and restores it with the embedded
  helper. No ComfyUI or CUDA runtime is imported.
- Native Windows backup and real-guard tests passed three repetitions, then the
  final suite passed again with the added leftover-pending and PowerShell cases.
  Windows file-handle identity operations required running these temporary-data
  tests outside the restricted sandbox. The native run found and fixed the
  SQLite final-sync issue: Windows requires a writable file handle for fsync.
- The PowerShell end-to-end test uses real Windows training and ComfyUI backup
  CLIs, a temporary host executor and a synthetic HTTP guard. Only Docker and
  Gateway HTTP are mocked, with unknown calls rejected. It verifies both ZIP
  roles, metadata, hashes, reconstruction, cleanup and refusal of a restored
  database with operations but no paired journal archive. Legacy v2 training
  restore and explicit incomplete v3 backup also pass.
- `scripts/test-comfy-storage-backup.ps1` passes syntax, role, legacy-version,
  missing-config and incomplete-policy checks without contacting any services.
- Full `go test -p 1 -count 1 -timeout 240s ./...` with isolated PostgreSQL,
  Python and FFmpeg passed: database 33.921 s, Gateway 109.936 s, Store 42.898 s.
  Final addressed `-race` update-agent/CLI tests passed after the last status
  and config-size changes (update-agent 6.173 s). No database code changed here.
- Full `go vet ./...` and Windows amd64 CGO-disabled `go build ./...` passed;
  no installed binaries were replaced.
- `git diff --check` passed, including the verification/runbook updates.

## Boundaries

The archive is a mutually checked pair of host journals, not an atomic snapshot
of PostgreSQL, GPU memory, input/output files and all concurrent application
activity. It contains no user media and no rebind/activation command. Historical
restores deliberately cannot prove live continuity or clear admission gates.

Unregistered host inventory, storage UI and installed-core/rollout acceptance
remain separate F11/D09 work. The automatic cleanup protocol is already locally
verified in the previous retention stage, not left to this backup stage.

No production service, installed agent, user ComfyUI process, GPU workload or
mining process was changed. The regression database was disposable, network-none,
unpublished and tmpfs-only, then removed by its verified container ID.
CLI/test binaries were built only under `artifacts`.
