# Input Cleanup Receipts - 2026-09-09

F11 server foundation. No manual deletion or new active-file exclusion is enabled.

## Changes

Migration 85 adds persistent input receipts and bounded last-attempt observations.
The upgrade preserves input identity, quota, expiry, retry time and attempt count;
pre-existing retries are marked `legacy_retry`, without inventing old receipts.
The existing batched retention worker keeps receipt history for 90 days, and the
database-storage policy identifies the new table as managed cleanup evidence.

`RecordComfyInputCleanup` locks the exact tracked identity, then commits each
terminal receipt together with removing the input/quota row. Failed receipt
storage rolls back that removal. Replays of closed IDs cannot credit bytes twice.
The old unconditional input deletion/defer methods and their worker call sites
are removed. Upload reservation release remains a separate pre-cleanup lifecycle.

Reserved and host-observed fingerprints remain separate. A mask may reserve more
quota bytes than ComfyUI eventually writes. The receipt records both identities
and only credits the observed length for an exact per-file `deleted` outcome.
Stored inputs must match their original tracked fingerprint. `missing` and
aggregate-only `legacy_confirmed` outcomes credit zero bytes.

Both input and output workers now share the same exact-response classifier.
Partial HTTP-error acknowledgments can close their exact successful inputs while
others remain pending. Conflicting duplicates, dry-run observations, changed
fingerprints and negative/out-of-range aggregate counts cannot become deletion
evidence. Receipt persistence uses a bounded context independent of cancellation
of the original host request. Failed observations retain the input/quota record,
original expiry, last outcome and six-hour retry time.

## Verification

- Upgrade from migration 84 and repeat migration, preserving existing retries.
- Database constraints reject freed bytes for missing/legacy outcomes.
- Four retry reasons, stale/duplicate identities and transformed reservations.
- Receipt-write failure leaves the input/quota row intact.
- Sixteen concurrent result replays produce one receipt.
- Missing/legacy replies credit zero; 90-day receipt retention is enforced.
- Real input worker: exact, partial HTTP 500, legacy, mismatch, unavailable,
  conflicting duplicate outcomes and invalid negative aggregate counts.
- Existing output receipt tests also exercise the shared response classifier.

Full `go test -p 1 -count=1 ./...` passed with isolated PostgreSQL: database
24.138s, Gateway 91.388s and Store 28.434s. Targeted `-race` cleanup tests passed:
database 3.944s, Store 3.050s and Gateway 3.642s. `go vet -p 1 ./...` and
`git diff --check` passed. Runtime source did not change between these checks.

Tests used synthetic data, read-only source mounts and an unpublished tmpfs
PostgreSQL container. Its mounts and network membership were verified before
removing the dedicated database and network. Production, ComfyUI, installed agents and GPU work were not
modified. No frontend layout or browser baseline changed in this backend stage.

## Remaining Boundaries

Receipt accounting is not a filesystem free-space measurement. A lost host
response followed by `missing` can undercount and is not reinterpreted as a
deletion. Durable host operation receipts remain necessary for exact recovery.

The existing postprocess-input protections remain in the candidate query; this
does not establish a general execution fence for ordinary uploads, unmanaged
ComfyUI work or concurrent path reuse. Input/output inventory, protected-reference
views, admission exclusion, selected preview/retry, training-cache inventory and
the storage workspace remain required by the full F11 design. No rollout occurred.
