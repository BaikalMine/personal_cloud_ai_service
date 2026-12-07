# Output Cleanup Receipts And Inspection - 2026-09-09

F11 server foundation, locally verified. This does not complete the storage
workspace, active-file exclusion or manual cleanup workflow.

## Changes

Migration 84 adds persistent output-cleanup receipts, original eligibility time,
last outcome and last attempt to the existing tombstone lifecycle. Existing
pending attempts remain intact; earlier retries are marked `legacy_retry` and
no historical deletion evidence is invented. Receipt history is bounded to 90
days through the existing batched database-retention worker.

`RecordComfyOutputCleanup` locks exact tombstone identities and commits each
terminal receipt together with removing its pending row. Replays do not credit
bytes twice. Failed receipt storage leaves the pending intent intact. The old
unconditional output-tombstone deletion/defer APIs were removed, including their
worker call sites; input cleanup remains unchanged for the next F11 stage.

Only exact per-file `deleted` acknowledgments credit the tracked logical file
length. `missing` and legacy aggregate-only completion credit zero. Partial
HTTP-error responses can still retain exact successful per-file outcomes;
unconfirmed files remain queued with a bounded reason and a six-hour retry time.
Conflicting duplicate outcomes, wrong identities and dry-run `matched` statuses
cannot become deletion receipts. Receipt persistence gets a separate bounded
context after the host call so cancellation does not discard available evidence.

Expired media candidates are re-read and row-locked in the queueing transaction.
A changed expiry or stale caller-supplied filename/size/hash cannot choose a
physical deletion target. Hidden-gallery lifecycle is retained as a reason when
retention later removes that media; hiding still does not mean immediate erasure.

The update agent has a separate authenticated `/v1/comfy-asset/inspect` endpoint.
It shares the existing rooted path, regular-file, size and SHA-256 checks, but
never calls removal. Unknown/trailing request fields and invalid batch sizes are
rejected. Windows stream/path metacharacters are refused in leaf filenames.
The client requires versioned, identity-matching observations, refuses redirects
and never falls back to deletion on an older agent. Incomplete inspection remains
an error with explicit per-file observations, not a fabricated successful preview.

## Evidence

| Check | Result |
| --- | --- |
| Full `go test -p 1 -count=1 ./...` with isolated PostgreSQL | All packages passed |
| Migration upgrade from 83, repeat migration, old-row preservation | Passed |
| Exact/missing/legacy byte accounting and receipt retention | Passed |
| Receipt-write failure and 16 concurrent result replays | Passed |
| Stale media expiry/identity and hidden lifecycle | Passed |
| Real worker with exact, partial-500, legacy, mismatch and unavailable responses | Passed |
| Read-only files/HTTP, authentication, trailing payload, protocol and redirect checks | Passed |
| Targeted Store/Gateway/update-agent/client race tests | All passed |
| `go vet -p 1 ./...` | Passed |
| Windows amd64 update-agent build, CGO disabled | Passed, not executed |
| `git diff --check` | Passed |

The final full run reported database 22.367s, Gateway 88.987s and Store 27.963s.
The later race run reported Store 2.112s, Gateway 2.439s, update-agent 1.021s and
client 1.033s. No runtime code changed between these final checks.

Tests used only synthetic host files and an unpublished PostgreSQL container
whose data directory was tmpfs. After verifying its mounts and network members,
the dedicated database and network were removed. The Windows executable existed
only in the disposable build container. Production, installed agents, ComfyUI,
GPU work and mining were not modified or restarted. This backend stage did not
change the storage layout and does not claim new browser acceptance.

## Remaining

Follow [the full F11 design](STORAGE_CLEANUP_DESIGN_2026-09-09.md): input receipts,
active/unconfirmed-file admission exclusion, selected manual preview/retry,
training-cache and normalized-model inventory, original-versus-trained artifact
handling, the storage workspace and controlled rollout are still required.

Acknowledged logical file length is not filesystem free-space measurement.
Missing after a lost deletion response can undercount; it is never treated as
proof of a deletion. Exact lost-response recovery will require a durable host
operation receipt when expanding the execution protocol. An empty queue alone
is not an active-file fence. No force-delete or force-release control was added.
