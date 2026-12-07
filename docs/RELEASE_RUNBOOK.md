# Gateway Release Runbook

Status: artifact packaging, offline checks, read-only database observation,
normal-runtime database binding, cooperative runtime database fencing,
restricted candidate route smoke, a persisted Docker preparation plan, selected
Gateway stop, an internal local host journal, protected runtime-fence recovery
tokens, original database connection configuration and a private PostgreSQL
archive stage with completion recovery, and a locally verified single-transaction
restore core and journaled creation of a separate database with protected
configuration and archived database properties, plus a journaled restore attempt
with complete-record recovery, live SQL resolution and explicit linked retry.
This is not an installation or production rollback procedure. F14 remains open.
See [packaging evidence](verification/RELEASE_ARTIFACTS_2026-09-10.md),
[database observation evidence](verification/RELEASE_DATABASE_PREFLIGHT_2026-09-10.md),
[runtime fence evidence](verification/RELEASE_RUNTIME_FENCE_2026-09-12.md) and
[runtime metadata evidence](verification/RELEASE_METADATA_2026-09-10.md).
The [candidate validation evidence](verification/RELEASE_CANDIDATE_VALIDATION_2026-09-12.md)
and [remaining coordinator design](verification/RELEASE_COORDINATOR_DESIGN_2026-09-12.md)
describe the new smoke boundary and the unfinished installation workflow.
See also [normal runtime database binding evidence](verification/RELEASE_RUNTIME_BINDING_2026-09-12.md).
The [Docker runtime binding evidence](verification/RELEASE_DOCKER_BINDING_2026-09-12.md)
adds an explicit local Engine/container/process/file/port observation.

## Build A Package

Use Windows with Git, tar and Docker Desktop Linux containers. Select a reviewed
commit containing the managed-release tooling. A dirty working tree is not
included: `git archive` exports only the selected commit. The version label does
not create a Git tag. Do not relabel the synthetic acceptance fixture as a release.

From the repository root, with an approved version and revision:

```powershell
./scripts/build-release.ps1 -Version $Version -Revision $Revision -Destination $NewReleaseDirectory
```

The destination must not exist. Optional `-SourceDirectory` selects another Git
root; optional `-BuiltAt` is an explicit UTC `YYYY-MM-DDTHH:mm:ssZ` timestamp.
Normally build time is generated at invocation. The script builds and saves two
Linux/amd64 images by immutable ID, exports ten Linux/Windows binaries, executes
their metadata-only commands and creates/verifies `manifest.json`.

It does not push/tag images, install agents, restart services, load models or
connect to the application database. Docker build dependency resolution can use
the network. Metadata probes use network-disabled Linux containers or short-lived
hidden Windows processes. Only use reviewed source: building and executing its
metadata commands is still code execution.

Failed output is retained and must not be installed. Choose a new destination
after fixing the failure. Preserve the previous accepted package independently.

## Verify And Compare

Use a trusted `release-tool.exe`, not an executable supplied by an untrusted
package. Check the manifest hash against an independently trusted record first:

```powershell
Get-FileHash -LiteralPath (Join-Path $CandidateDirectory 'manifest.json') -Algorithm SHA256
& $TrustedReleaseTool --mode verify --directory $CandidateDirectory
if ($LASTEXITCODE -ne 0) { throw 'Release file verification failed.' }
```

Verification does not load Docker images, extract archives, run package binaries
or inspect the live database. Keep the directory immutable during and after
verification. Hashes alone do not authenticate a publisher; there is no signature
or automatic trust bootstrap in this version.

After separately verifying the previous package and trusting its manifest:

```powershell
$json = & $TrustedReleaseTool --mode compare --directory $CandidateDirectory --previous $PreviousManifest
if ($LASTEXITCODE -ne 0) { throw 'Release comparison failed.' }
$decision = $json | ConvertFrom-Json
$decision
```

An exit code of zero means the comparison ran, not that deployment is allowed.
Read `can_upgrade`, `binary_rollback`, `restore_required` and `reason`.

| Catalog relationship | Schema decision |
| --- | --- |
| Identical full catalogs | Upgrade and binary rollback allowed on schema dimension only |
| Previous catalog is an exact prefix | Forward migration possible; prepared restore required for rollback |
| Candidate older, identity mismatch or unknown catalog | No upgrade approval |

This is a static catalog comparison, not a live compatibility gate. Existing
database migration code independently rejects unknown/newer versions and changed
checksums. Runtime agent protocols, data formats, jobs and persistent journals
must also remain compatible before any rollback is authorized.

## Observe The Database

Use the current trusted tool with `database-preflight` support and explicitly set
`DATABASE_URL` through the operator's secret environment. The command does not
read a local `.env` automatically or accept the connection string as an argument.
Both the candidate and previous package files are verified before opening the
database. The declared previous package is not proof of the running build; match
that separately against authenticated runtime metadata.

```powershell
$json = & $TrustedReleaseTool --mode database-preflight --directory $CandidateDirectory --previous-directory $PreviousDirectory
$exitCode = $LASTEXITCODE
if ($json) { $observation = $json | ConvertFrom-Json; $observation }
if ($exitCode -ne 0) { throw 'Database observation failed or has blockers; no installation is authorized.' }
```

The report uses one read-only repeatable-read snapshot, bounded to 15 seconds
after file verification. It checks the actual migration identities, known reader
support and 15 categories of unfinished work or unresolved outcomes. Old known
catalogs explicitly mark features not introduced yet as `applicable=false`.
Unknown catalogs, missing tables, timeout and permission errors never count as an
empty workload. An operational error returns a stable failure code and, where
available, SQLSTATE without raw connection diagnostics.

Exit zero means only `database_checks_passed=true` at `snapshot_at`. The report
always has `scope=database_observation` and `deployment_authorized=false`. It
does not fence admissions, inspect processes, prove remote GPU inactivity,
validate all schema DDL, check backup consistency or authorize installation.
Related counts may describe the same job and must not be added as job totals.
Queued work, expired held leases and unconfirmed cleanup outcomes remain visible;
the tool never deletes or resolves them. A release coordinator must re-observe
under its own verified workload fence and establish the restore policy.

The coordinator-facing `InspectDatabaseOnConnection` variant uses the exact
supplied physical connection. Call it inside `RuntimeRelease.WithQuiescentConnection`
for the final observation under exclusion. The standalone CLI above still uses
its ordinary read-only pool and never claims exclusive ownership.

The original packaging acceptance fixture predates this CLI mode. Its embedded
tool is not the current preflight tool, and the synthetic fixture must not be
installed in production.

## Bind Normal Gateway To Its Database

The coordinator-facing `release.ObserveGatewayDatabase` API accepts the explicitly
selected database pool, a verified installed-package directory, its independently
trusted exact manifest hash, a literal-loopback origin and an ordinary admin
session. It verifies the manifest and every package file before sending HTTP.
There is no new login bypass, mutating CLI or installer command. The caller must
obtain the admin session from an independently trusted target; this API neither
logs in nor logs out that caller-owned session.

Gateway builds declaring `release-runtime-binding` protocol 1 expose
`GET /admin/release/binding` inside existing admin authorization on both listeners.
The route is unavailable in restore-drill and candidate-validation modes. It
does not accept the release operation token as a substitute for normal auth.

The probe holds two random exclusive advisory locks on a dedicated physical
coordinator connection. HTTP sends only the backend PID and nonzero random lock
class, not the two random lock values. Gateway reads exactly those two locks
through its own application store, scoped to `current_database()`, and returns
a domain-separated SHA-256 proof with its build report. The client checks the
exact build and contracts against the verified package, then rechecks the proof
on the original still-live connection. All paths discard that connection instead
of returning a locked session to the pool. The challenge itself performs no DDL
or DML. Existing normal authentication may refresh `sessions.last_seen_at`;
release state, workload records and schema are not changed by the observation.

Use direct/session-affine PostgreSQL, not transaction pooling. Redirects, proxies,
remote origins, cached responses, unexpected JSON, mismatched builds, stale
connections and fabricated proofs fail closed. The public report omits the
cookie and proof, has `scope=runtime_database_binding`, and always retains
`deployment_authorized=false`.

This catches an honest runtime pointed at the wrong database, including another
database in the same cluster. It is not cryptographic attestation of a process,
image or hostile SQL server: a compromised runtime or privileged database actor
is outside this observation's trust boundary. The trusted host driver must still
bind immutable installed bytes, startup configuration and exact live identity.
The observation does not fence writers and may become stale immediately after
completion. It must be incorporated into operation ownership and revalidated by
the eventual driver before mutation; a stored successful report is not a permit.

## Observe The Installed Docker Gateway

`docker-binding` combines that database challenge with read-only Docker Engine
observations. It requires a trusted local Engine socket/pipe, an independently
selected Engine ID, the full immutable container ID, the container TCP port and
its literal-loopback published origin. A container name or mutable image tag is
not accepted. The package and manifest hash describe the **installed** Gateway,
not the candidate being considered for a later release.
For the current Compose layout, the public port can be observed through
loopback; the LAN-only admin host binding is not a loopback origin. Do not change
production port bindings merely to satisfy this observer.

Set `DATABASE_URL` and `RELEASE_BINDING_SESSION` through the operator's protected
environment. The session is an ordinary administrator session obtained from an
already trusted target; it is neither a release operation token nor a password.
The command never logs in, logs out, renews credentials or reads a local `.env`.
Do not paste these values into arguments or retain them in public logs.

```powershell
& $TrustedReleaseTool --mode docker-binding --directory $InstalledDirectory `
    --manifest-sha256 $InstalledManifestSHA256 --docker-endpoint $LocalDockerEndpoint `
    --engine-id $TrustedEngineID --container-id $SelectedContainerID `
    --container-port $GatewayContainerPort --public-url $GatewayLoopbackOrigin
if ($LASTEXITCODE -ne 0) { throw 'Installed runtime binding failed; no release action is authorized.' }
```

Supported local transports are an explicit Windows pipe such as
`npipe:////./pipe/dockerDesktopLinuxEngine` and a Unix socket such as
`unix:///var/run/docker.sock`. TCP/SSH endpoints and Docker environment/context
overrides are not used. The observer speaks the versioned Engine API v1.47 to a
trusted Linux/amd64 daemon; unsupported daemons fail without a compatibility
fallback. Socket/pipe access retains its normal host ACL requirements.

Before sending the Gateway session cookie, the observer verifies:

- Exact installed package files, manifest hash and immutable container image ID.
- A running, non-paused/non-restarting container with a read-only root, no
  privileged or shared host/container PID/network mode, and direct
  `/app/gateway` entrypoint without command arguments in `/app`.
- No volume/bind/tmpfs mount obscuring `/app` or the executable.
- The selected origin's address and host port map to the selected container port.
- The daemon-reported process is the container's main process or its direct
  Docker-init child. The executable archive contains exactly the expected regular
  file, with its size and SHA-256 matching the verified package.

The ordinary Gateway/database proof then runs, followed by repeat process,
container lifetime, full configuration/mount/network fingerprint and Engine ID
observations. Any mismatch refuses the result. No command executes inside the
container, no image is loaded or pulled, and no service is stopped or restarted.
The command uses only Engine GET requests plus the temporary database challenge
and normal authentication described above.

Successful reports have `scope=docker_gateway_binding` and always keep
`deployment_authorized=false`. They omit environment values, mount sources,
socket paths, cookies, raw Engine output and private configuration fingerprints.
Reported PIDs belong to the Linux Engine's PID namespace, including Docker
Desktop's VM; they are **not Windows process IDs** and must never be passed to
`Stop-Process` on the Windows host.

This is still a point-in-time observation, not atomic exclusion or cryptographic
attestation against a hostile daemon, host or runtime. It does not validate
backup ownership, lock a selected service, cover native Windows agents or make
a saved report a future action token. The coordinator still needs persistent
integration of host ownership, identity revalidation before each bounded service action,
coherent backup/prepared restore and the complete release/recovery drill.

## Local Host Journal Boundary

The internal `HostJournal` API provides an installation-wide OS lock, private
host storage, owner epochs and durable intent/observation records outside the
application database. [Host-journal evidence](verification/RELEASE_HOST_JOURNAL_2026-09-12.md)
describes filesystem/ACL checks, actual process-crash and partial-write tests.
There is no installation command or web mutation endpoint using it yet.

The driver must pin one trusted journal directory and installation ID for every
controller. Initialize only a NEW directory on persistent local storage outside
all package, database, workload and restore paths. Never create a second journal
to bypass a busy/damaged one, restore an older journal with application data or
delete it to clear the admission fence. Copying a log into replacement files is
not a supported recovery procedure. Keep the parent namespace trusted.

An intent must be flushed before a side effect. Unknown outcomes survive close,
process death and owner changes and block new effects until an observation names
the exact intent. History retains earlier activation so recovery can distinguish
pre-activation from post-activation failure. Corruption/partial writes fail closed
without automatic truncation. The hash chain is not hostile-host or anti-rollback
attestation. Storage faults can require operator intervention.

Host epochs are separate from DB epochs. A journal record, plan digest or terminal
report hash is not verified service identity or permission to mutate. The driver
still needs operation-wide ownership, bounded service control, stage policy,
trusted connection configuration, coherent backups and the complete release drill.

## Runtime Recovery Token Boundary

The host journal now supports protected preparation/reconciliation of the runtime
controller token and an in-process callback that retains host ownership while
using it. [Recovery-token evidence](verification/RELEASE_RUNTIME_RECOVERY_2026-09-12.md)
includes real Linux/Windows owner crashes, DPAPI, partial writes and PostgreSQL
fence recovery. This does not store a database login password or validate the
caller's actual connection. There is still no installation CLI using this API.

Windows uses current-user DPAPI and the private journal directory's ACL. Recovery
must use the correct account/profile; do not broaden to machine-wide protection
or repair ACLs automatically. Linux uses verified owner-only filesystem access,
not at-rest encryption. Neither is a hostile-host or disaster-recovery guarantee.

Prepare before dispatching a DB fence. An observed preparation binds exact
operation/manifest/plan/database/file identities and the pre-fence DB epoch, which
is not the host epoch. A pending preparation may accept its complete file after
inspection; partial material remains blocked. Never regenerate a lost token after
an observed preparation. Never infer that a callback failed before its effect:
errors can also arise during post-action validation. Close never unfences.

For a copied active control record, explicitly select `RestoreSourceSHA256` to
rebind the original token to the distinct target file/database and same pre-fence
epoch. Do not generate a new token, copy the encrypted file, omit its lineage or
treat successful credential preparation as evidence of a complete valid restore.
The current test copies only control metadata, not database/workload content.

## Persisted Docker Preparation Plan

The internal `ObserveDockerHostPlan` API verifies both complete packages and
captures exact package-directory, Engine/container/process/executable/config/
port and same-challenge-session PostgreSQL identities. `plan.Operation()` hashes
the full private payload. Begin a host operation with that exact spec before
`PrepareDockerPlan`; it writes a private purpose-bound file with its own durable
intent and receipt. The normal admin session cookie is not retained.

`ReadDockerPlan` loads committed historical evidence. `ReconcileDockerPlan`
handles only interrupted private-file preparation: complete bytes are flushed
and reread, absence is recorded without retry, and corruption remains unresolved.
Windows uses current-user DPAPI/ACLs; Linux uses owner-only permissions without
claiming encryption. Treat the directory as secret recovery material because
the saved Docker configuration can contain credentials.

`Revalidate` requires a fresh trusted DB handle and ordinary admin session. It
does not automatically reconnect from saved Docker credentials. Any package,
configuration, container lifetime or database identity change rejects the saved
plan. PostgreSQL identity access must already be permitted; the API grants no
privileges. A postmaster restart invalidates the observation, and a cluster
identifier alone does not distinguish a physical clone.

The scope is explicitly `docker_gateway_preparation_v1`, **not** an executable
installation plan. No service-control CLI is exposed. A deployment driver must
still bind connection configuration, coherent backup/restore targets, private
candidate listeners and required native/worker obligations before mutation.
See [persisted-plan evidence](verification/RELEASE_DOCKER_PLAN_2026-09-13.md).

## Original Database Configuration

The internal `PrepareDockerDatabaseConfiguration` API stores a caller-selected,
reachable PostgreSQL TCP URL only after matching the original plan's physical
database identity. Prepare it before any fence attempt. It has its own protected
file, purpose-bound context and durable intent/receipt. Windows uses current-user
DPAPI/ACLs; Linux uses owner-only permissions, not encryption. Never place the
URL in command-line flags, status reports or journal messages.

User/password/host/port/database and TLS mode must be explicit. Ambient `PG*`
environment settings, service aliases, duplicate/unknown URI options and implicit
home-directory client certificates are refused. TLS references bind original
file identity and bytes; they are not copied or restored by this API. Verify TLS
modes require an explicit root certificate, and client cert/key are paired.
The configured connector retains parsed options for later physical connections.

`BeginConfiguredDockerGatewayFence` opens this committed connection and performs
the normal live-plan/admin verification before fencing. After an owner restart,
`ResumeConfiguredDockerGatewayFence` uses the original configuration and token
without a new DSN or normal HTTP session. It cannot create a missing fence,
rotate credentials or select a restored database. Once committed, missing or
changed configuration also blocks service actions on an existing controller.

`ReconcileDockerDatabaseConfiguration` handles interrupted file preparation only:
complete original material must pass fresh DB/TLS checks and sync; absence is
recorded without retry; partial or conflicting material remains unresolved.
This does not publish a database port, discover routing, archive TLS files or
produce a complete executable installation plan. See
[connection-configuration evidence](verification/RELEASE_DATABASE_CONFIGURATION_2026-09-13.md).

## Selected Gateway Stop Primitive

The internal host API can now fence and stop the one Gateway selected by a
committed preparation plan. This is a building block, not a release command or
permission to skip a complete installation plan. Prepare the original token
using `plan.RuntimeRecoveryBinding(preFenceEpoch)` before beginning the fence.
`BeginDockerGatewayFence` revalidates the complete live binding with the ordinary
admin session, flushes an intent, checks the exact DB identity before mutation,
and acquires the fence. `ResumeDockerGatewayFence` only reacquires an existing
matching active fence; it cannot create one during recovery.

`StopDockerGateway` requires that live controller and saved original material.
It verifies packages, Engine, full container ID, original lifetime, process,
configuration and executable before flushing a stop intent and sending one
bounded stop. Successful HTTP acknowledgement still requires a fresh stopped
state and a live-controller postcheck. No ComfyUI or unselected container is
stopped. Privileged external Docker actions must be excluded operationally:
Engine stop does not atomically check a container start timestamp.

On any uncertain result, keep the fence and host intent. Reopen with the original
material and use `ReconcileDockerGatewayStop`, which sends only GETs. A running
container is unknown, not permission to retry: a lost request may still execute.
Missing, replaced or restarted containers also remain unresolved. Stopping the
selected Gateway is not proof of whole-installation quiescence or backup safety.
See [service-control evidence](verification/RELEASE_DOCKER_SERVICE_CONTROL_2026-09-13.md).

## Original Database Archive

The internal `ArchiveDockerDatabase` API uses the original protected connection
after selected Gateway stop, actual controller binding and exclusive database
runtime ownership. It verifies both packages, runs the final database preflight
and exports a snapshot on that exact physical owner connection for a separately
verified `pg_dump`. It does not invoke the broad `backup.ps1` procedure.

Archive bytes remain in the original private host directory with a separately
protected completion record. `ReadDockerDatabaseArchive` verifies committed
bytes; `ReconcileDockerDatabaseArchive` never reruns a dump or adopts output
without its original completion record. A partial/crashed attempt stays unresolved
and admission stays fenced. The binary archive is not encrypted; an interrupted
attempt may retain an owner-only plaintext password file until an explicit
abandoned-attempt policy handles it.

The receipt explicitly does not claim a coherent files/journals backup or a
tested restore. It cannot authorize migration, candidate startup or activation.
PostgreSQL 16 database creation properties are now stored with new archives;
cluster-global role backup and remote/native file writers still need the complete
installation/recovery plan. See
[archive evidence and remaining work](verification/RELEASE_DATABASE_ARCHIVE_2026-09-13.md).

The separate development gate creates and removes only its own fixtures:

```powershell
./scripts/test-release-archive.ps1 -DockerEndpoint $LocalDockerEndpoint -BuildImage $GoBuildImage
```

This is a test command, not a production backup/restore command.

## Prepared Database Restore Core

`BootstrapRuntimeRestore` installs only an active persistent fence in a verified
empty target, under exclusive controller/runtime locks. It rejects the source's
physical database identity and does not create the application migration catalog.
Closing or losing the controller does not admit application traffic.

The internal restore runner consumes a fully verified private spool through
stdin, uses a fixed single-transaction `pg_restore` invocation and binds client
lifetime to its coordinator. Real PostgreSQL tests cover commit, archive error,
cancellation and parent death during DDL, with no partial restored data or change
to the original database. Windows process/job and spool behavior are also tested
natively. See [restore core evidence](verification/RELEASE_DATABASE_RESTORE_CORE_2026-09-13.md).

The prepared runner now exposes a synchronous barrier before the first archive
byte. Its caller can durably bind the actual child PID and creation time to an
attempt before returning success. Preparation failure kills and reaps the child
without reading the spool. Linux identities also bind boot and PID namespace;
exit observation uses pidfd on Linux and a process handle on Windows. Observation
failure stays unknown, and recorded identities are never used to signal a PID.
The journaled attempt below now binds this callback to a protected writer record.
Child exit remains a prerequisite for SQL reconciliation, not proof of commit or
permission to retry. See [writer identity evidence](verification/RELEASE_DATABASE_WRITER_IDENTITY_2026-09-13.md).

This core is not a production command. The target-creation and journaled-attempt
stages below bind configuration, archived properties and process ownership.
SQL-only outcome reconciliation without a complete attempt record is still
required for interrupted attempts. A changed/unchanged bootstrap table OID is not an
authorization to acknowledge or retry an uncertain operation. Full coherent
backup, activation and rollback remain unavailable.

## Journaled Database Target

The internal `CreateDockerRestoreDatabase` API creates a new PostgreSQL 16
template0 database on the original verified cluster after source fence, selected
Gateway stop and committed archive. It copies database properties captured with
that archive, binds the actual new OID and preserves the active runtime fence.
The target connection changes only the database name in the protected source
configuration; no caller-supplied replacement DSN is accepted.

Creation intent precedes SQL. Its protected completion record is synchronized
before journal acknowledgement. `ReadDockerRestoreDatabase` checks historical
evidence; `ReconcileDockerRestoreDatabase` additionally resumes source/target
ownership and verifies live fence/properties without changing them. Existing
names and partial or replaced records are never adopted. Even an absent target
with an unresolved creation intent stays unknown; automatic retry/deletion is
not implemented. Old archives lacking database properties remain archive-only.

This stage does not run `pg_restore`, change services or authorize activation.
Its receipt explicitly says `restored: false`. See
[target creation evidence and remaining work](verification/RELEASE_DATABASE_TARGET_2026-09-13.md).

## Journaled Database Restore

`RestoreDockerDatabase` runs one committed archive into its receipted target.
Source and target controller ownership remain held. The target must contain only
its bootstrap objects, with no other sessions or prepared transactions. The host
intent precedes an immutable protected chain: prepared binding, actual writer
identity before stdin, then completion after process exit and SQL verification.
The completion file is synchronized before journal acknowledgement.

`ReadDockerDatabaseRestore` exposes historical database-only evidence, never a
coherent files/database backup or an activation permit. Recovery through
`ReconcileDockerDatabaseRestore` checks the original chain, exited child,
live controllers/fences, target properties, result OID and migration/workload
observation before acknowledging the pending intent. It never runs pg_restore.
When only the original prepared/writer chain exists, an exact credential proof
and prior credential cleanup are mandatory. Live SQL must prove either the
unchanged bootstrap (`not_applied`) or the restored catalog (`applied`), under the
fixed unfiltered single-transaction writer contract. An OID change alone is not
accepted. Recovery creates a separate immutable `resolved` record bound to the
original writer, then synchronizes and rechecks it and live SQL before the host
acknowledgement. A crash after resolution resumes from that original record.
Missing writer evidence, partial/replaced/conflicting terminal files, changed
bindings, orphan credentials, live/unobservable processes, extra SQL sessions or
catalog drift remain unknown. No old phase is reconstructed or overwritten.
Even a proven rollback does not authorize another restore through the ordinary
API. The complete install workflow remains open. See
[attempt evidence](verification/RELEASE_DATABASE_RESTORE_ATTEMPT_2026-09-13.md) and
[SQL resolution evidence](verification/RELEASE_DATABASE_RESTORE_RESOLUTION_2026-09-15.md).

`ReadDockerDatabaseRestoreOutcome` verifies the latest terminal host receipt and
its complete immutable ancestry; it is not a live SQL check. An explicit
`RetryDockerDatabase` call must supply that exact `not_applied` receipt. Pending,
applied, unproven or stale results are rejected without a new writer. Both SQL
owners must be reacquired, and the predecessor's original bootstrap/OID,
properties and observation digest are checked again before the new intent and
again before archive input. A generic host-journal `not_applied` entry alone is
insufficient without its protected SQL-resolution record.

The retry gets a distinct target hash and new prepared/writer/terminal files,
linked to the immediately preceding attempt and its exact protected receipt.
Its restore timeout or trusted client file may change, but tool identity/hash,
PostgreSQL major version and private environment are freshly checked. Archive,
destination receipt/configuration, operation and epoch cannot change. Old files
are never deleted, reused or overwritten. Iterative chain validation rejects
forks, duplicate targets, a successor after unknown/applied and damaged ancestors.
Recovery and credential cleanup always select the latest attempt with its exact
options. A crash before sufficient writer evidence still remains unknown; retry
does not create a bypass. See [retry evidence](verification/RELEASE_DATABASE_RESTORE_RETRY_2026-09-15.md).

New writer records also protect the original temporary password file's identity,
length and digest. The proof must match the destination configuration before any
archive input; completion preserves that exact proof. Older complete records
remain readable, but a missing proof never authorizes cleanup.

`CleanupDockerDatabaseRestorePassword` is a separate internal cleanup operation
for a pending restore. It validates the original archive/target and writer chain,
proves the recorded child exited, and removes only the matching private file.
An already absent file is synchronized as an idempotent cleanup result. Changed
content, replacement identity, broad permissions, hard links, an unexpected
ambient file or an unobservable/live writer all fail closed. This operation makes
no SQL connection and does not append a restore observation, remove a fence or
permit retry. Crashes before a valid writer/proof record remain unresolved.
See [credential cleanup evidence](verification/RELEASE_DATABASE_RESTORE_CREDENTIAL_2026-09-13.md).

## Runtime Fence Boundary

Gateway and inference-worker builds declaring `release-runtime-fence` protocol 1
hold a shared session lock on every physical database connection. Migration 93
adds durable release state. An active fence rejects new runtime connections,
including restore-drill startup, without clearing itself. Existing pooled
connections may still write until they close; idle connections also count.

The internal controller API can obtain exclusive database ownership only after
all cooperating connections have closed. Controller close or failure preserves
the active fence. Resume and explicit unfence require the same operation token,
manifest identities and epoch. No mutating operator command is exposed yet.

This requires direct/session-affine PostgreSQL, not transaction pooling. It is
not proof that legacy binaries, external SQL clients, agents or GPU work have
stopped. The first upgrade from a pre-93 database needs explicit bootstrap
coordination; the compatibility startup path does not supply that coordination.
A backup containing an active fence must retain it on restore. Do not manually
delete the record or use ordinary restore-drill mode as a cutover bypass.

The release coordinator still needs operation-wide integration of package/runtime
binding and all required service lifecycles, final workload observation, coherent
backup and prepared restore, orchestration of the validation window below and an
explicit activation decision.

## Restricted Candidate Validation

Gateway builds declaring `release-validation` protocol 1 support a separate,
permanently restricted process mode. It is not an alternative production startup
mode. The controller must already own the active durable fence and must first
quiesce every cooperating runtime connection. Its explicit
`AllowValidationConnections` call grants validation connections while retaining
the normal runtime fence. No CLI to create this grant or activate a release is
provided yet; only the isolated integration fixture orchestrates the whole window.

Candidate process configuration, supplied through the controller's environment:

| Variable | Required value |
| --- | --- |
| `RELEASE_VALIDATION_MODE` | `true` |
| `RELEASE_OPERATION_ID` | Exact current operation ID, 32 lowercase hex characters |
| `RELEASE_OPERATION_TOKEN` | Secret current operation token, 64 lowercase hex characters |
| `RELEASE_OPERATION_EPOCH` | Actual positive fence epoch, not the preceding expected epoch |
| `RELEASE_CANDIDATE_MANIFEST_SHA256` | SHA-256 of the exact trusted candidate manifest bytes |
| `PUBLIC_ADDR`, `ADMIN_ADDR` | Explicit literal-loopback addresses with nonzero ports |

Ordinary database/session configuration is still required. Credentials without
validation mode, wildcard/hostname listeners, and combining validation with
restore-drill mode are rejected. Do not add these values to ordinary production
Compose configuration or log the operation token.

Startup checks the exact migration catalog without applying or repairing it.
Migrations, when required by a future coordinator, must run on its exclusive
owner connection before opening validation. The candidate does not bootstrap
accounts, perform startup cleanup, start background loops or contact configured
upstreams. It uses a separate temporary media spool. Both HTTP listeners require
`X-Gateway-Release-Token` and a live controller grant at every request boundary.
Only the release-smoke allowlist is admitted; generation, proxying, downloads,
streaming, permits and ordinary mutations remain unavailable. `/readyz` returns
503, and `/internal/release/validation` reports `production_ready=false`.

Real login and logout retain their ordinary password, authorization and CSRF
checks and normal database effects, including sessions and audit events. This
mode is deliberately **not** a SQL read-only connection. Use a designated existing
administrative smoke account. No account is automatically created for the check.

Once a trusted controller has opened the restricted candidate listeners, set
`RELEASE_SMOKE_USERNAME` and `RELEASE_SMOKE_PASSWORD` in the trusted tool's secret
environment alongside the four operation identity/credential variables above.
The tool does not read `.env` or accept passwords/tokens as command arguments:

```powershell
$json = & $TrustedReleaseTool --mode validation-smoke --directory $CandidateDirectory --public-url $CandidatePublicOrigin --admin-url $CandidateAdminOrigin
$exitCode = $LASTEXITCODE
if ($json) { $smoke = $json | ConvertFrom-Json; $smoke }
if ($exitCode -ne 0) { throw 'Candidate smoke failed; keep the release fenced.' }
```

Origins must be literal-loopback HTTP(S) URLs with explicit nonzero, distinct
ports, the same hostname and scheme, and no path, query, fragment or credentials. For
example, `http://127.0.0.1:18122` and `http://127.0.0.1:18123`. HTTPS uses normal
certificate validation. No proxy environment or redirect is followed.

Before any HTTP request, the tool checks the exact manifest hash and every
package file. Before sending the account password, both listeners must report
the expected operation, epoch, manifest hash and exact Gateway build/platform/
contracts from that package. A reported build identity is not cryptographic
attestation of a running process; process/image binding remains controller work.

The smoke then checks normal login enforcement, nine authenticated HTML pages,
page-specific roots and account ownership where available, the authenticated
admin build report, selected denied workload routes and session cleanup. Cleanup
uses the rendered logout CSRF and replays the old cookie to confirm server-side
session invalidation. Failed/ambiguous cleanup is reported as `unconfirmed` and
never counts as success. Reports bind the operation ID, actual epoch, manifest
hash and candidate build, with stable check names and no credentials, cookies,
URLs, CSRF tokens or response bodies.

Success means only `scope=candidate_route_smoke` at the reported time; the report
always says `deployment_authorized=false`. It does not prove agents, GPU work,
media generation, browser behavior, external auth, backups or deployment health.
Controller loss revokes the validation grant but preserves the durable fence.
To return to exclusive work, the controller revokes the grant with `TryQuiesce`
and must stop the candidate and wait for all its connections to close. Requests
already admitted may finish; revocation is not an in-flight request cancellation.
Validation never transitions itself into a normal Gateway process.

## Deployment Gate Still Open

The managed installer and cutover workflow are not implemented yet. Do not use
the legacy Gateway git-reset/rebuild rollback as a migration-safe substitute.
Required work before production release:

1. Identify the running build, actual database catalog, required agent protocols,
   selected components and exactly which processes will restart.
2. Fence new work and establish a consistent, verified backup of the database,
   media and relevant executor/training/ComfyUI journals with an explicit restore
   target. The existing restore drill is not a production cutover procedure.
3. Load and inspect candidate images before replacing a running component.
   Gateway-only changes must use no-deps semantics and never restart user ComfyUI.
4. Run authenticated route-specific smoke and health/agent checks; a build report
   or a login redirect alone is not release readiness.
5. Permit binary-only rollback only after all relevant contracts pass. With new
   migrations, use the prepared restore workflow under the same workload fence;
   never automatically activate restored journals or repeat uncertain GPU work.
6. Add release checks to CI while preserving existing screenshot, workflow and
   integration gates, then complete the isolated deployment/rollback drill.

Existing backup scripts have broader service scope, including Open WebUI pause;
do not invoke them blindly as a Gateway-only release helper. No production
commands for these unfinished steps are provided here.
