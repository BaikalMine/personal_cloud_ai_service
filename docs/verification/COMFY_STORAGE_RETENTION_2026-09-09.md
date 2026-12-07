# Guarded ComfyUI Retention

F11 implementation stage, 2026-09-09. Repository implementation and isolated
acceptance only; this does not complete F11/D09 or deploy the feature.

## Lifecycle

The new `comfy_storage_cleanup` maintenance worker replaces legacy automatic
host deletion when `COMFY_STORAGE_CLEANUP_ENABLED=true`. The default is unchanged
and false. It runs one bounded batch per 15-minute interval, with a three-minute
worker timeout and bounded error backoff. The old media worker still converts
expired database media into durable output tombstones but does not delete host
files in guarded mode; the old input worker also makes no host-delete requests.

Migration 91 records operation origin as `manual` or `retention`. Existing
operations, including deleted-actor records, remain manual. A retention operation
has no user actor or actor-name snapshot. Administrative confirmation cannot
adopt it, and retention cannot adopt a saved manual preview.

Selection, saved request, audit and the sole dispatch grant commit in one
transaction under the shared GPU resource and input-manifest publication locks.
Concurrent workers cannot create abandoned previews or send the same deletion
twice. Commit failure or an ambiguous commit response never authorizes Execute.
A committed claim left behind is recovered by its original ID, not re-executed.

The selection is bounded to 50 due registry entries, across stored inputs and
existing output tombstones. Filtering precedes the limit: reservations, active
references, unknown manifests, future eligibility/retry timestamps, unknown
fingerprints, case-insensitive input aliases and retained output paths do not
crowd out eligible records. Selection versions and admission are revalidated by
the same transaction helpers as manual operations. Ready GPU work has priority;
held/uncertain work, permits and storage claims remain blocking.

Once claimed, the worker uses the existing executor call and result persistence.
Recovery reads or fences, requires both executor fencing and guard closure, and
settles receipts, quota and admission atomically. Failed file outcomes retain a
six-hour retry delay. Missing files contribute zero bytes. No new batch can pass
an unresolved claim, including after the original process disappears.

Restore drill mode does no host or database work through this worker. Disabling
new guarded cleanup preserves the existing recovery worker for durable claims.
There is no new force-delete, force-unlock or browser-supplied system origin.

## Verification

Addressed PostgreSQL tests passed for 16 concurrent claims, original-ID replay,
empty selection, no abandoned previews, manual/system ownership separation,
ready-work priority, expired ready intent, failed-audit rollback, a 50-file batch
followed by the remaining ten files, retry deadlines, reserved uploads,
case-insensitive input aliases, retained output media, live input references,
unknown historical manifests and future retention deadlines.

HTTP tests use the actual update-agent executor and temporary files with a
synthetic guard protocol server. Success, lost response after execution, request
never received, failed guard closure, host restart and disabled-new-operation
recovery passed. They verify exact bytes, remaining files, one Execute call,
no administrator dependency, no immediate retry of deferred files, already-missing
and changed-file outcomes, and restore drill/disabled no-op behavior. Existing manual operation checks passed after the
shared transaction-helper extraction.

Final checks passed without runtime changes between them:

- Full `go test -p 1 -count=1 -timeout 240s ./...` with a dedicated PostgreSQL and
  `COMFY_GUARD_TEST_PYTHON=python3`: all packages passed. Database 32.025 s,
  Gateway 101.714 s, Store 40.172 s and update-agent 1.825 s.
- Two addressed race passes for Comfy storage and generation input references:
  database 11.553 s, Store 21.838 s and Gateway 12.541 s, all passed.
- Full `go vet ./...` and Windows amd64 `CGO_ENABLED=0 go build ./...` passed.
  Cross-built programs were not installed or executed.
- `git diff --check` passed. The disposable PostgreSQL was verified as network
  `none`, no published ports, tmpfs-only data and no persistent mounts, then
  removed. Existing previews and shared build/module caches were retained.

The accepted full run used `ai-gateway-comfy-storage-tests:20260909`; race used
`ai-gateway-comfy-storage-race:20260909`. An initial full run with the older
thumbnail test image failed two guard checks because that image lacks Python.
It is not counted as acceptance; the full run was repeated with Python present.
No test was disabled or weakened to work around that environment error.

## Remaining Work

Coordinate backup/restore of both Comfy storage journals, inventory unregistered
host files and complete the storage workspace with browser acceptance. Installed
ComfyUI/core acceptance and rollout remain separate. No production service,
installed agent, live ComfyUI, GPU workload or mining process was changed.
