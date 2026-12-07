# ComfyUI Storage Executor - Local Verification

## Scope

The opt-in Windows update-agent now implements the host half of the F11 selected
cleanup protocol. `internal/updates/comfy_storage.go` owns canonical requests and
evidence validation. The update-agent owns execution, its private journal and
the authenticated ComfyUI guard window. No Gateway manual retry endpoint or UI
was enabled. Installed agents, ComfyUI, GPU work and production were not changed.

An optional `comfyui.storage` object contains `journal_directory`, `guard_url`
and `guard_token`. The journal must be an existing private absolute directory
outside the ComfyUI working/input/output trees. The exact guard URL ends in
`/ai-gateway/storage/window`; credentials/query/fragment/redirects are rejected.
The token is the dedicated existing ComfyUI guard key, never a user session key.
Do not add this object to a working configuration until the remaining Gateway
admission, reference, backup and rollout gates are complete.

## Execution Contract

- Requests bind protocol 1, operation ID, executor identity, guard journal
  identity, registry key/version and exact file path/length/SHA-256. Selection
  ordering is canonical. Duplicate keys, case-alias paths, traversal, Windows
  devices/streams and ambiguous path spellings are rejected.
- The private journal records a random executor ID plus filesystem identities
  for the journal, receipt directory and both data roots, and a hash of the guard
  configuration. Root/configuration replacement fails closed. This is not proof
  against deliberate journal rollback or arbitrary local filesystem tampering.
- A real OS file lock serializes cooperating processes, including fencing and
  component installation. Windows uses `LockFileEx`; Unix tests use `flock`.
  No in-memory-only lock or elapsed lease is treated as executor closure.
- `pending.json` is persisted before requesting the guard hold. The executor
  requires an exact authenticated `held` response, checks the complete selection
  read-only, then records mutation intent before unlink. Each unlink rechecks
  rooted metadata/hash and records its own result. Directory links are rejected.
- A changed preflight target rejects the entire selection. Changes during actual
  removal remain per-file failures. Missing files credit zero bytes. Only a
  successfully removed, exactly matched file contributes its logical length;
  this is not measured filesystem allocation or a hard-link deduplication claim.
- A journal failure stops execution. Repeated execute requests never resume
  deletion from a pending/closed ID. A crash after unlink but before receipt
  persistence leaves that outcome unknown, including zero confirmed byte credit.
- Fencing acquires the same OS lock and persists local closure before asserting
  `executor_fenced: true` to the guard. It also closes never-received IDs, blocking
  late execute/hold requests. A guard timeout or identity mismatch keeps
  `guard_closed=false`; read/fence retries cannot execute more deletions.
- Terminal results are archived only after guard closure. Receipt publication
  before stale pending-pointer removal is recoverable. After 90 days, detail is
  replaced with a compact `expired` receipt retaining ID/hash/host identity and
  closure indefinitely. The command runs this pruning hourly.

The authenticated agent routes are `GET /v1/comfy-storage`,
`POST /v1/comfy-storage/execute`, `POST /v1/comfy-storage/fence` and
`GET /v1/comfy-storage/operations/{id}`. Requests/results are bounded, versioned,
no-store and identity checked. Errors do not expose local paths or keys. The
client has no application-level execute retry, redirect or legacy-delete fallback.

When `comfyui.storage` is configured, the two legacy direct-delete routes return
409 `storage_operation_required`. Read-only inspection remains available.
Without this new object, their preceding behavior is unchanged. This explicit
compatibility boundary prevents old automatic cleanup from bypassing a new host
window; the Gateway automatic-worker transition is still required before rollout.
Updates through this server are blocked while a storage operation/window is
unresolved. Disable older duplicate agent listeners before enabling the protocol.

## Verification

- Complete update-agent and updates package suites passed in Linux, including a
  real Python guard process. Addressed `-race` passed for both complete packages.
- Tests exercise canonical identities, retained byte accounting, whole-selection
  rejection, missing/changed files, cancellation, corrupt records, failures at
  each journal boundary, lost hold/close replies, fence-before-execute, pruning,
  restart, independent instances and a genuine second-process OS-lock probe.
- Real server/client tests cover all operation routes, authorization, bounded
  JSON, malformed/foreign evidence, no redirects/fallback, legacy-route refusal,
  component-install exclusion and safe partial closure evidence.
- The real Python guard test admits a synthetic prompt and proves it excludes
  cleanup. It then holds an actual file operation, checks upload/prompt rejection,
  kills only its synthetic guard process, restarts from the same SQLite journal,
  verifies that admission remains blocked, finishes cleanup and verifies replay
  preserves a rebuilt file. No ComfyUI/CUDA module is imported by this fixture.
- Native Windows Go tests passed three repetitions, including file identity,
  `LockFileEx`, a second process, HTTP round trips and junction rejection. Generic
  symlink creation was skipped for missing Windows privilege; the Linux symlink
  and native Windows junction counterparts passed without changing OS settings.
- The real Go/Python guard integration separately passed three times on Windows.
  All 62 Python GPU/storage tests also passed natively with ResourceWarning
  promoted to errors. The separate test environment lives only under ignored
  `artifacts/comfy-guard-venv`, using aiohttp 3.13.5. ComfyUI Python was not changed.
- Windows file-identity queries were denied inside the execution sandbox. The
  same primitive and complete native suite passed in the ordinary user context,
  without changing ACLs or weakening the implementation.
- Full `go vet -p 1 ./...` passed. Full Go/PostgreSQL acceptance subsequently
  passed in the combined media/Python image during the
  [input-reference stage](GENERATION_INPUT_REFERENCES_2026-09-09.md), including
  updateagent/updates and the real Python guard fixture. The initial guard-only
  image lacked ffprobe; media tests were not skipped to obtain the passing run.
  `git diff --check` passed.

The standard focused guard script includes the new Go packages and real-guard
integration. The host CLI compiles with the new maintenance hook.

## Remaining Boundaries

The host trusts Gateway to select only authorized expired tracked inputs or
existing output tombstones, protect all queued references and claim durable
shared-resource admission. Those Store/Gateway operations are not implemented by
this host endpoint. Registry inspection remains read-only in Gateway.

The guard assumes one owning ComfyUI process and audited handler-scoped writes.
Unmanaged local writes, detached custom-node work, side-effecting GET routes,
hostile filesystem mutation, hardware failure and journal rollback are not
covered. Journal writes preserve the last complete record across a process crash;
they are not a power-loss/physical-disk durability certification.

Both this update-agent journal and the separate guard SQLite journal must be
preserved by coordinated backup/restore before rollout. The training archive does
not contain them. Do not reset IDs, overwrite newer journals with older snapshots,
silently rebind physical roots, or clear a Gateway gate to recover availability.
Installed-core acceptance, full Gateway integration, storage UI and the complete
F11/D09 and broader roadmap remain open.
