# F14 Coordinator Implementation Boundary - 2026-09-12

Status: implementation design for the remaining managed-release workflow, not
an implemented installer or deployment approval. The accepted components are
listed separately in the release runbook. The production system was not changed.

## Existing Code To Preserve

- `internal/release/manifest.go`, `pack.go`, `image.go`: immutable package file
  hashes, image archive identity, component reports and exact schema comparison.
- `internal/database/runtime_release.go`: operation-bound durable admission
  fence, controller session ownership and exclusive runtime connection ownership.
- `internal/database/runtime_validation.go`: explicit temporary validation grant
  retaining the normal runtime fence. Controller loss revokes the grant.
- `database.MigrateOnConnection`: migration on the exact owner session, with no
  transparent pool substitution. The running tool's catalog must match the
  verified candidate catalog before it can be used as the migrator.
- `release.InspectDatabaseOnConnection`: the existing read-only observation on
  that same session. Invoke it inside `WithQuiescentConnection`, not independently
  as proof of exclusion. It remains a point-in-time observation, not a permit.
- `release.SmokeValidation`: package-bound real authentication and route checks
  against both restricted listeners, without workload dispatch or activation.
- `release.ObserveGatewayDatabase`: normal-admin authenticated, live-session
  challenge observation of the Gateway store's actual database, checked against
  the installed package report. See the separate runtime-binding evidence.
- `release.ObserveDockerGateway`: selected local Engine/container/process/file/
  published-port observation enclosing that database proof. The native Windows
  pipe/real Docker gate covers this Docker-specific observation, not service
  ownership, a durable journal or a later activation permit.
- `release.HostJournal`: private local host storage, OS-held installation lock,
  owner epochs, hash-chained intents/observations and current-operation history.
  Real Linux/Windows process loss preserves unknown work; the integrated driver
  and stage policy are still required. See the separate host-journal evidence.
- `HostJournal.PrepareRuntimeRecovery` / `ReconcileRuntimeRecovery` /
  `WithRuntimeRecovery`: a protected runtime-controller token, including explicit
  rebinding of the original token for copied active control records. The host
  lock is retained during a trusted callback. DB login configuration, actual
  binding verification and external-effect stage policy remain driver duties.
- `release.ObserveDockerHostPlan`, `DockerHostPlan.Revalidate` and host-journal
  plan persistence/reconciliation now retain concrete package, Docker config,
  process and original-session database identity. The deliberately limited
  `docker_gateway_preparation_v1` scope is not an executable deployment recipe:
  the future driver must reject it as such. Recovery paths, DB login resolution,
  candidate listeners and stage policy still require a complete install plan.
  See `RELEASE_DOCKER_PLAN_2026-09-13.md` for evidence and boundaries.
- `HostJournal.BeginDockerGatewayFence` / `ResumeDockerGatewayFence` and
  `StopDockerGateway` / `ReconcileDockerGatewayStop`: the original protected
  plan/token is now bound to a physically verified DB controller and one exact
  Gateway stop. Intent precedes mutation; reconciliation never repeats a stop
  and an absent fence is not created during resume. The real Docker fixture
  confirms unselected services remain running, so this does not establish
  operation-wide quiescence. See `RELEASE_DOCKER_SERVICE_CONTROL_2026-09-13.md`.
- `PrepareDockerDatabaseConfiguration` / `ReconcileDockerDatabaseConfiguration`
  and configured fence begin/resume now retain the original explicit DB login
  with purpose-bound private storage and TLS-file references. The actual DB is
  checked before preparation and again on the physical fence controller before
  writes. A configured restart needs no new DSN and cannot regenerate lost
  credentials. This does not resolve routing or configure a new restore target;
  see `RELEASE_DATABASE_CONFIGURATION_2026-09-13.md`.
- `ArchiveDockerDatabase` / `ReadDockerDatabaseArchive` /
  `ReconcileDockerDatabaseArchive`: a verified pg_dump imports the snapshot held
  by the original exclusive controller, and a protected completion record binds
  the resulting private archive. Real PostgreSQL restore and child-crash tests
  cover this database-only boundary. It cannot acknowledge the full coherent
  backup stage or authorize restore/migration/activation; see
  `RELEASE_DATABASE_ARCHIVE_2026-09-13.md`.

The new installer must not call `installGitService`/`rollbackGitService` in
`internal/updateagent/controller.go`. Those methods fetch/merge/build and then
reset/rebuild on failure without checking database migration compatibility.
Leaving that code present does not make it a managed-release implementation.

`scripts/backup.ps1` names live containers directly, dumps PostgreSQL before
exporting training/storage archives, and pauses OpenWebUI. It is not a scoped
Gateway-only coordinator. The training and Comfy storage exporters provide
useful integrity checks, but their local critical sections do not by themselves
hold one global release/backup window across all exports and the database dump.

## Coordinator Ownership

One local host coordinator must own the complete operation. Its journal and
exclusive host lock live outside the application database, because that database
may need replacement during recovery. A controller session lock alone cannot
prevent an old host operation from activating a different database after restore.

The operation specification must bind verified previous/candidate manifest bytes,
the explicitly selected components, exact installed process/container identities,
their configuration and persistent paths, the actual application database, the
candidate's private listeners, and a new backup/recovery destination. A service
name, Git checkout, mutable Docker tag, successful TCP connection or standalone
version report is insufficient binding evidence.

Runtime reports are not cryptographic attestation. The trusted host driver must
also inspect the selected immutable image or installed executable, startup
command, mounts/overrides and running process. The Docker observation now checks
the selected running image, executable, process and published port around the
database challenge; a separate database snapshot still cannot replace that check.
The host ownership/journal and selected Gateway stop are now integrated;
native-agent identity binding, all required service lifecycles and operation-wide
revalidation must still precede exposed production mutation.
The observations are not hostile-runtime/privileged-host attestation protocols.
Docker-reported PIDs belong to its Linux Engine namespace and must never be used
with Windows host process-kill APIs.

The operation token is separate from account credentials. Neither belongs in
command arguments, logs, durable public reports or web UI. Runtime-controller
tokens and the original DB connection now have host-native restricted storage;
restored-target connections still need explicit verified configuration and lineage.
Journal records use allowlisted fields and
stable failure codes, not copied command output or configuration bodies.

## Ordered Execution

| Stage | Required evidence before advancing |
| --- | --- |
| Verify | Trusted manifests, every package file and image identity, supported contracts, explicit selection, host/database binding |
| Plan | Exact affected processes and paths, migration policy, prepared recovery target, no implicit dependency restarts |
| Fence | Durable runtime record created/resumed for these manifest hashes and epoch; host ownership retained |
| Drain | Declared cooperating writers stopped by exact identity; remote executor obligations resolved; no assumption from PID absence alone |
| Observe | Exclusive owner connection acquired; final catalog and all workload observations pass on that connection |
| Backup | One coherent database/files/journals window; complete hash manifest and verified prepared restore |
| Migrate | Candidate catalog matches trusted migrator; exact owner session applies forward migrations |
| Validate | Restricted candidate starts on private listeners; exact catalog required, no background/upstream execution |
| Smoke | Operation-bound route smoke succeeds, including server-side logout; separate required agent/health checks pass |
| Reacquire | Validation grant revoked; candidate stopped; all its connections closed and exclusive ownership reacquired |
| Activate | Explicit decision committed to host journal; only selected normal components/configuration activated |
| Observe Live | Actual installed identity and health checked; public admission outcome recorded without pretending earlier smoke proves production readiness |

All externally visible effects need an intent record before dispatch and an
observed result afterwards. A timeout or lost acknowledgement means unknown, not
failed and not safe to retry. Resume must inspect the exact process/container,
database and filesystem identities before repeating any stage. It must never
infer success from the presence of a lock file or a previous success message.

An empty database workload is necessary but not sufficient: standalone agents,
external SQL clients, unmanaged ComfyUI calls and legacy pre-protocol binaries
are outside the shared runtime locks. The first managed rollout needs an explicit
bootstrap procedure rather than reclassifying these participants as cooperating.

## Recovery Policy

Before activation, failure leaves ordinary runtime admission fenced. Stop the
candidate, revoke validation and reacquire exclusive ownership before evaluating
recovery. Do not unfence in `defer`, `finally`, process-exit cleanup or a generic
error handler.

Binary-only recovery requires identical full migration catalogs **and** confirmed
compatibility of runtime contracts, persistent data formats and executor journals.
The current `CompareSchema.BinaryRollback` result covers only the schema
dimension; it cannot authorize rollback alone.

When a prepared restore is required, restore into a new isolated target. Never
drop/recreate the active database or restore its control table underneath the
session that is supposed to exclude writers. The old target remains durably
fenced. Revalidate restored hashes, catalog, ownership, credentials, journal
relationships and unresolved outcomes before selecting it for any activation.
The host journal must distinguish old and restored database bindings even when
the copied application control record contains the same operation ID and epoch.

After normal activation, new writes may already exist even if a later health
check fails. An automatic restore of the pre-release snapshot could lose them.
Post-activation failure therefore needs a fresh fence and observed workload/data
state, followed by an explicit recovery policy; it is not the same branch as a
pre-activation candidate rejection.

## Component Scope

Gateway-only release must not restart, replace or terminate user ComfyUI or
OpenWebUI processes, nor invoke a broad Compose dependency update. If a selected
component requires an incompatible peer upgrade, planning must expose that
additional selection rather than silently expand it.

Service control must be bounded to revalidated identities. A reused container
name or PID after inspection is not the original target. Build/package creation
is separate from live installation; no release stage fetches a mutable branch or
builds production from a dirty working tree.

## Tests Required For The Driver

Before exposing installation from the existing administrative update surface:

1. Run a complete successful release with real packaged previous/candidate
   binaries, real PostgreSQL and an untouched independent ComfyUI process witness.
2. Repeat with a forward migration and a forced candidate-smoke failure; verify
   prepared restore, exact previous data/files/journals and retained admission
   fencing until explicit recovery activation.
3. Inject process/connection loss at each stage and after each external effect
   but before acknowledgement. Resume must inspect state without duplicate work.
4. Reject changed package files, replaced targets, stale epochs, wrong database
   binding, busy executors and incomplete backups before the next mutation.
5. Fail health after normal activation and prove that new writes are not silently
   replaced by the old backup or an unverified binary rollback.
6. Preserve all current workflow, screenshot, authentication, storage and restore
   gates. Include the actual release drill in CI; mocks alone are insufficient.

The remaining implementation order is integrating host/runtime/database binding
with persistent operation ownership and targeted service control, coherent backup/prepared
restore, then the integrated stage runner and failure-injection drill. Existing
low-level APIs and the local validation smoke do not close these requirements.
