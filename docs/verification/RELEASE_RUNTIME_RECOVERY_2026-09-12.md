# F14 Protected Runtime Recovery Token - 2026-09-12

Status: internal recovery-token storage integrated with the host journal, with
local Linux/Windows acceptance. This is not a complete installer, backup/restore
implementation, service-control driver or deployment approval. No production
database, service, agent, credential or application configuration was changed.

## Implemented Boundary

`internal/release/host_recovery.go` adds three methods to `HostJournal`:

- `PrepareRuntimeRecovery` records an intent, creates a new protected file,
  flushes it and its directory, reads it back and records the observed byte hash.
- `ReconcileRuntimeRecovery` inspects an interrupted preparation. A complete
  correctly bound file is accepted without rewriting it. Confirmed absence is
  recorded as `not_applied`, without automatically retrying creation. Partial or
  invalid material remains unresolved and unchanged.
- `WithRuntimeRecovery` makes the recovered `database.RuntimeReleaseRequest`
  available only to a trusted in-process callback while retaining the host mutex
  and OS lock. It checks material before and after the callback. It does not open
  a database, verify the callback's actual connection, mutate a fence, activate a
  service or authorize a release.

The stored secret is the random 32-byte runtime-controller token, not a database
login password, account cookie or general configuration backup. Database
connection credentials and the verified concrete host plan must still be supplied
through trusted persistent host configuration by the integrated coordinator.
The caller must freshly verify actual database identity before using a binding.

The binding identifies the database by a verified digest and its PRE-fence epoch.
It is distinct from the host owner epoch. Installation, current operation, exact
previous/candidate manifest hashes, plan hash, database binding, journal root/file
and secret-file identity are all included in the protected context. New owner
epochs do not change that context, so the original secret can survive a process
restart without changing the database's operation or epoch.

One deterministic filename per destination/epoch uses a hash, never a raw DSN or
token. Files are bounded to 32 KiB, created exclusively and never overwritten or
rotated. The journal contains only the preparation effect, target digest and
observed file-byte hash. Existing journal ACL, rooted-handle, file-identity,
hard-link, local-filesystem and corruption checks remain in force.

The new `prepare_runtime_recovery` effect is an additive journal-v1 enum value.
Older readers that do not support it refuse the log; there is no downgrade
fallback or claim that an old coordinator can read this operation history.

## Host Protection

On Windows, `host_recovery_windows.go` uses current-user DPAPI with
`CRYPTPROTECT_UI_FORBIDDEN`, without `CRYPTPROTECT_LOCAL_MACHINE`, a prompt or a
description. Additional entropy binds the complete context, including the actual
secret-file identity. The private directory's current-user/SYSTEM DACL is
inherited by the file and checked on every read. The account performing recovery
must retain access to both that directory and its DPAPI material. There is no
fallback that changes ACLs or broadens encryption to all local users.

DPAPI is a user-account protection boundary, not an assertion against a
privileged host or a compromised account. Profile/key loss can make material
unavailable. No cross-account or cross-host export/migration protocol is included.
The native test proves current-user protect/unprotect and process restart, not a
second-account penetration test or recovery from a lost Windows profile.

On Linux, `unix-owner-only-v1` explicitly means owner-only filesystem protection,
NOT encryption at rest. The payload encoding is not encryption. The directory
and file must pass the existing UID/mode/single-link/local-filesystem checks.
Keep these files on persistent private storage, outside application data and
ordinary exported backups; encrypt the host storage according to deployment
policy when offline disk access is in scope.

Tokens exist in process memory while used. Temporary byte buffers are cleared
where practical, but Go strings/callback copies are not guaranteed secure memory.
Trusted callbacks must not log or retain credentials. In particular, a JSON
exclusion tag on `RuntimeReleaseRequest.Token` is not a guarantee against an
arbitrary formatter in caller code. Public journal/history data and library
errors never contain the token, DSN, filesystem path or copied callback error.

## Interrupted Effects

Only an observed successful preparation permits credential use. A complete secret
file alone is not enough. A pending preparation can be reconciled after a new
owner takes the OS lock; its ciphertext/file bytes are not regenerated.

Once preparation was observed, a missing or damaged file is NOT a reason to mint
a replacement token. That token may already own an active database fence.
Read/permission/context failures leave admission policy and journal intents alone.
Actual partial writes poison the current owner; reopen can inspect the still-valid
journal, but a partial secret remains blocked rather than being deleted or reused.

A callback error is redacted. A post-callback file/journal failure can occur after
an external effect has already happened. Neither means `not_applied`; the driver
must retain the effect intent and inspect the exact database/service before any
retry. Close and error handling never call `Unfence`, clear an intent, delete a
secret or mark the operation finished. The callback must not call its host journal
recursively while the mutex is held and must use bounded I/O/deadlines.

## Restored Database Lineage

An isolated restore can copy an active control record with the ORIGINAL token
hash. Generating a new token for that copied record would not recover ownership.
`RestoreSourceSHA256` therefore explicitly selects the operation's original
database credential and the same pre-fence epoch. Preparation verifies that
source's successful journal receipt and protected file, then seals the SAME token
into a NEW file bound to the distinct restored database and file identity.

Lineage is included in the intent digest and protected context. The filename is
still unique per destination/epoch, so changing or omitting lineage cannot create
a conflicting second credential. A copied raw file, a wrong source/epoch or an
unobserved source is refused. After successful preparation, the destination file
can be read independently even if the original file is later lost. There is no
implicit search for another source or automatic lineage-chain inference.

This only preserves token continuity. It does not create a restore target, verify
backup contents, prove its actual database identity, authorize selecting it or
permit replacing post-activation writes with an older backup.

## Verification

Common tests cover invalid inputs without journal changes, missing preparation,
wrong database/epoch, finished operations, no rotation, exact receipt/context
checks, missing/empty/partial/changed/oversized files, unknown envelope fields,
copied files and hard links. They also cover redaction, retained host ownership
during callbacks, post-callback loss, explicit restore lineage and refusing a
transplanted file even when its byte hash was manually recorded by a test caller.

Real child-process tests stop at three points: before file creation, after the
file is flushed but before its observation, and after completed preparation.
Only the exact child process is killed and waited. Reopen retains a pending intent
where appropriate; complete material yields the same token hash without rewriting
bytes; observed absence permits a separately requested new preparation.

The database crash fixture commits a real PostgreSQL fence, intentionally omits
the journal acknowledgement, then loses the owner process. A new host owner
recovers the secret, resumes the SAME operation/epoch and acquires exclusion;
normal runtime admission remains denied. The fixture then copies only the
control record into a second freshly migrated database and verifies explicit
token rebinding and ownership there. Both databases remain fenced after all
controller/host closes and after deliberate loss of the source secret file.
This is a real two-database CONTROL-RECORD test, not a full database/files restore.
Its supplied binding digests are fixture identifiers; it does not replace the
separate actual-runtime/database observation protocol.

Linux also forces a genuine 100-byte partial secret write by lowering only a
child process's `RLIMIT_FSIZE`; the journal remains readable and the partial file
remains unresolved. Windows checks DPAPI round trips, changed entropy/blob,
absence of the plaintext token in persisted ciphertext, and a real broad-ACL
refusal. The native test creates its own labelled PostgreSQL/network, publishes
only to `127.0.0.1`, and runs the same database crash/lineage scenario through DPAPI.
The parent script retains label-scoped fallback cleanup and process deadlines.

`scripts/test.ps1` includes `HostRecovery` in the PostgreSQL release gate;
`scripts/test-release-runtime.ps1` includes it in native Windows execution along
with existing host-journal and actual Docker Gateway binding tests.

Final results on the completed code:

- Full `go test -p 1 -count=1 -timeout=240s ./internal/release ./cmd/release-tool
  ./internal/database` with separate PostgreSQL: **PASS**, release 24.071s,
  CLI 0.011s, database 54.354s.
- Two-pass `go test -race -p 1 -count=2 -timeout=240s` selecting
  `HostRecovery|HostJournal|DockerGateway|RuntimeBinding|ValidationSmoke` in those
  same packages with PostgreSQL: **PASS**, release 57.406s, CLI 1.025s, database
  2.685s. This is Linux race instrumentation, not a Windows race claim.
- Native Windows `scripts/test-release-runtime.ps1` using the explicit local
  Docker Desktop pipe and Go 1.26.6 build image: **PASS**, no skipped tests.
  Actual DPAPI/database owner-crash and copied-control-record recovery passed
  (5.29s); the existing real Docker Gateway binding/CLI fixture also passed
  (22.76s). Native current-user encryption and subprocess recovery were executed,
  not merely cross-compiled.
- Full `go vet ./...` and Windows/amd64 `CGO_ENABLED=0 go build ./...`: **PASS**.
  Both PowerShell test scripts parsed successfully and scoped `gofmt -l` was
  empty. No dependency was added.
- The separate PostgreSQL fixture was inspected by exact ID as network-disabled,
  with no published ports/bind mounts and with tmpfs data, then removed after
  all dependent tests completed. Every native gate completed its label-scoped
  cleanup; subsequent release-label container/network/image listings were empty.
  All child processes were waited to termination. Existing services and caches
  were preserved.

No full application Go/PostgreSQL, browser/JS/screenshot, real-GPU or complete
hosted CI run is claimed for this backend-only step. No screenshot baseline was
changed. Existing packaging/Docker-fixture evidence retains its synthetic-build
scope and is not production release approval.

## Remaining Scope

The integrated coordinator still needs verified persistent concrete plans and
connection configuration, exact service control, native-agent binding, coherent
database/files/executor-journals backup, verified prepared restore, ordered stage
execution, normal activation, post-activation recovery and the complete release
failure-injection drill. No new mutation CLI or web endpoint is exposed here.
General credential export/rotation/retention and host-profile disaster recovery
are not implemented. Do not treat this primitive or its test callbacks as an
installation procedure.

## Primary References

- [Windows DPAPI protection and account scope](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata).
- [DPAPI decryption and additional entropy](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptunprotectdata).
- [Host journal evidence and filesystem assumptions](RELEASE_HOST_JOURNAL_2026-09-12.md).
