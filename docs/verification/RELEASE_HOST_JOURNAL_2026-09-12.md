# F14 Local Host Ownership And Journal - 2026-09-12

Status: internal host-journal implementation and local acceptance. This is not
an installer, service-control implementation, deployment permit or complete
release/recovery drill. Production services, application data and agents were
not changed.

## Ownership Boundary

`internal/release/host_journal.go` owns one installation-wide journal handle and
OS lock until explicit close or process exit. The integration must pin one
trusted directory and installation ID in host configuration and require EVERY
cooperating release/recovery controller to use it. Creating a second directory
for the same installation is not an alternative recovery procedure and does not
share this lock. The API does not discover or enroll installed services.

`InitializeHostJournal` only creates a new private directory and exclusive new
`host-journal.jsonl`; it never adopts an existing directory, repairs permissions,
truncates a journal or overwrites a previous installation. Initialization that
is interrupted can leave an unusable directory; it is not silently retried.
`OpenHostJournal` requires both existing files and the original installation ID.

- Windows uses a protected directory DACL granting full access only to the
  current process user and SYSTEM, with inheritance to child files. Each access
  checks the current owner, all allow ACE principals, effective owner rights,
  non-null DACL and directory inheritance protection. Administrators are not
  added as an ordinary access grant. Privileged administrators can still take
  ownership and are outside this threat boundary.
- Linux requires the current effective UID, no group/other permission bits and
  a single link for the regular journal file. Recognized filesystem types are
  ext, XFS, Btrfs, tmpfs and overlay; other types fail closed. The latter two are
  useful for isolated fixtures, not a claim that ephemeral storage is suitable
  for a production recovery journal.
- Windows requires a fixed local drive and checks the actual resolved path of
  each opened handle as well as the supplied path, excluding UNC/network and
  device-path inputs. Junction/symlink roots and non-regular/multiply-linked
  journal files are refused. Linux also refuses symlink roots/files.
- A rooted directory handle, separately opened directory, named journal and
  open journal handle must keep matching filesystem identities. The initial
  record binds the directory and file identities. Copying a complete journal
  into a different directory or replacement file is not accepted as recovery.
- `flock(LOCK_EX|LOCK_NB)` on Linux and `LockFileEx` on Windows lock the journal
  handle itself, not a separate replaceable lock filename. Contention returns
  `ErrHostJournalBusy`; there is no PID/age-based stale-lock deletion.

Keep the journal on operator-provisioned persistent local storage, outside the
application database, release package, workload data and every restore target.
Its parent namespace must be trusted too. The local checks do not certify a
physical disk, storage durability, mount administration or a hostile host.

## Durable Protocol

Each open flushes a new monotonically increasing owner epoch. This host epoch is
NOT the PostgreSQL runtime-fence epoch and must not be substituted for it.

`Begin` records a new non-secret 32-hex operation ID, exact previous/candidate
manifest SHA-256 values and the reviewed plan SHA-256. The plan must bind selected
services, actual runtime/database identities, configuration, persistent paths,
private candidate listeners and recovery destinations. The journal only records
the supplied digest; package/plan/evidence verification remains mandatory in the
integrated coordinator. An operation ID cannot be reused anywhere in the log.

`Intent` flushes an allowlisted effect and exact target digest BEFORE dispatch.
Only one effect may be unresolved. `Observe` names that exact intent sequence
and an evidence digest: `applied` or `not_applied` resolves it; `unknown` preserves
it. Process restart and owner-epoch change do not resolve an intent. A timeout,
missing acknowledgement or previous report is never proof of `not_applied`.
`Finish` refuses a pending intent and records a caller-verified terminal report
hash; it does not validate the stage policy or authorize activation.

`OperationHistory` returns a detached, validated history for the current
operation, including earlier completed activation and subsequent recovery
intents, plus owner changes. It is historical evidence, not current service
state. The driver must inspect actual effects after any interruption.

Records are canonical JSON lines with schema, sequence, previous SHA-256 and
record SHA-256. Reopen and every API operation recheck the full bounded chain,
permissions and filesystem identities. Non-canonical/duplicate/unknown fields,
wrong sequence/epoch, invalid transitions and incomplete final lines fail closed.
The limit is 16 MiB; there is no automatic rotation or destructive repair.

Each append performs a complete write and file sync before returning success.
A write/sync/post-write identity failure poisons the handle and returns stable
`ErrHostJournalIO`, meaning persistence is uncertain. Do not dispatch after an
intent persistence error. A full record may nevertheless exist on reopen, so
recovery must inspect rather than retry blindly. A partial tail is retained and
blocks reopening. Linux initialization also syncs the directory and its parent; Windows has no
portable directory-fsync equivalent here. Storage/power-loss recovery may need
operator intervention.

This hash chain detects accidental corruption, not malicious same-user rewriting
or restoration of an older valid prefix after process loss. There is no external
monotonic anchor, signature, anti-rollback counter or journal-restore protocol.
Never restore this journal together with application data or delete it to clear
a release fence. Close/failure does not unfence a database, stop/start a service,
finish an operation, roll back data or erase pending work.

The journal contains only allowlisted identifiers, hashes, enums and timestamps,
not cookies, operation tokens, database URLs, command output or configuration
bodies. Errors and public snapshots do not disclose filesystem paths or ACL SIDs.
Restricted recovery-credential storage is still required by the coordinator.

## Acceptance

New tests cover lifecycle, operation-ID reuse, invalid transitions without file
changes, conflicting owners, unknown outcomes, exact intent matching, activation
history across owner changes, detached history copies, concurrent intent calls,
wrong installation, copied/replaced files and directories, hard links, damaged
records, unknown/duplicate fields, reordered records and a retained partial tail.

The subprocess gate starts the actual test executable, proves cross-process lock
contention, waits for an fsynced stop intent, kills only that owned child, waits
for termination, then reopens with a new epoch. The pending symbolic stop survives
and a blind repeat is rejected until an explicit `not_applied` observation is
recorded. This fixture uses a test evidence digest; it does not implement service
control or claim to verify an actual service-stop observation.

Linux adds permission/symlink/live-directory-replacement tests and an actual
partial-write fixture: only a child test process lowers its `RLIMIT_FSIZE`, its
journal append reaches the file-size limit, the owner becomes poisoned and a
subsequent opener refuses the retained partial bytes without changing them.

Windows adds real DACL changes (Everyone read/write, inheritance, null DACL),
local-path checks and a real temporary directory junction. The original symlink
test lacked the token privilege; it was replaced by the junction gate, which
does not skip on this host. Initial Windows compilation also caught a missing
exported access-mask constant and a typed-flag mismatch; both were corrected.

`scripts/test.ps1` includes `HostJournal` in the release gate.
`scripts/test-release-runtime.ps1` runs native Windows `HostJournal` tests in the
same freshly compiled binary as the real Docker Gateway binding test, retaining
its isolated fixture ownership, deadlines, hidden process and cleanup checks.

Final results:

- Complete `go test -p 1 -count=1 -timeout=180s ./internal/release ./cmd/release-tool`
  against a separate PostgreSQL: **PASS**, release 21.130s, CLI 0.012s. This
  includes the final actual partial-write and Linux filesystem checks.
- Final two-pass `go test -race -p 1 -count=2 -timeout=180s -run
  'HostJournal|DockerGateway|RuntimeBinding|ValidationSmoke'
  ./internal/release ./cmd/release-tool` with PostgreSQL: **PASS**, release 41.384s,
  CLI 1.026s. This is a Linux race run, not a Windows race claim.
- The only subsequent production-code change added parent-directory sync during
  Linux initialization. After that change, all `HostJournal` tests passed again
  with `-race -p 1 -count=2 -timeout=120s` (**10.589s**), including both actual
  partial-write and process-crash passes. Windows code was unchanged.
- Native `scripts/test-release-runtime.ps1 -DockerEndpoint
  npipe:////./pipe/dockerDesktopLinuxEngine -BuildImage golang:1.26.6-alpine`:
  **PASS**, including the final handle-resolved local-path check, DACL changes,
  real junction, actual owner-process crash, history and no skipped tests. The
  unchanged real Docker binding fixture also passed (23.09s), including restart
  detection and native release CLI execution. Its packaged binaries retain the
  synthetic-fixture scope described in the Docker binding evidence.
- Full Linux `go vet ./...`, repeated after the parent-sync change: **PASS**. Full Windows/amd64
  `CGO_ENABLED=0 go build ./...`: **PASS**. Both PowerShell scripts parsed without
  syntax errors. Native tests were cross-compiled by Go 1.26.6 and executed on
  this Windows host, not merely cross-compiled.
- Scoped `gofmt -l` was empty; `git diff --check` passed (the repository's
  existing LF/CRLF conversion warnings are unrelated to whitespace errors).
- The temporary PostgreSQL was inspected by exact ID as network-disabled, without
  published ports or bind mounts and with tmpfs data, then removed after all
  dependent tests completed. All native gate invocations finished their cleanup;
  subsequent release-label container/network/image listings were empty. Test
  processes were waited to termination. Existing services and caches were kept.

No browser, JS, screenshot, real-GPU, full application Go/PostgreSQL or complete
hosted CI run is claimed for this backend-only change. Existing screenshot
baselines are unchanged. The full application regression from the preceding
Docker-binding step is separate evidence, not relabeled as this turn's run.

## Remaining F14 Work

Integrate this ownership handle and journal into the trusted host driver, with
protected recovery credentials and exact service/runtime/database revalidation.
No new installation CLI or administrative mutation endpoint is exposed here.
Targeted service control, native-agent binding, coherent database/files/journals
backup, verified prepared restore, stage-policy enforcement, normal activation,
post-activation recovery and the complete fault-injection release drill remain
open. Existing database fences and standalone Docker observations must be held
and revalidated by that integrated driver, not treated as saved action permits.

## Primary References

- [Windows handle-based security inspection](https://learn.microsoft.com/en-us/windows/win32/api/aclapi/nf-aclapi-getsecurityinfo).
- [Windows exclusive file locking](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-lockfileex).
- [Windows local drive classification](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-getdrivetypew).
- [Linux filesystem type constants](https://raw.githubusercontent.com/torvalds/linux/master/include/uapi/linux/magic.h).
