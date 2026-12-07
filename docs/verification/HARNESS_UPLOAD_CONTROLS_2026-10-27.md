# Harness Upload Controls

Release: `20261027-harness-upload-controls-r1`.

Uploads now show recent-window throughput, estimated remaining time and a
separate server-save phase. Unknown or stalled rates do not retain a misleading
ETA. The workspace toolbar includes an accessible cancel control; cancelling a
multi-file selection stops the active request and does not start queued files.
Native chat attachment cards reuse the same meter and expose their existing
abort action through a visible 44 px target. Completed files are not deleted
by cancellation.

The workspace server explicitly cancels a pending body reader when the request
is aborted, allowing its temporary-file cleanup to complete even on a stalled
stream. Existing size, path, session and exclusive-publication checks remain.

## Checks

- All 64 pinned Harness tests passed, including throughput/ETA, zero-speed
  stalls, native card patch syntax/idempotence, browser transport cancellation,
  500 MiB integrity and stalled-stream temporary-file cleanup.
- Chromium rendered the real patched FileCard and workspace FilesToolbar with
  real Harness React/ReactDOM at 390 and 1440 px. A controlled XHR transport
  supplied deterministic byte progress. Speed and ETA rendered, cancellation
  invoked abort exactly once, the queued second file was not sent, controls
  became usable again, and no viewport overflow or page errors occurred.
  This component fixture used synthetic data, not production chats.
- Separate real HTTP requests to an isolated Harness were interrupted for both
  native chat attachments and workspace files. No partial uploads remained.
- Both owned QA containers were removed by verified immutable ID and label.

Only Harness was recreated after idle checks. Gateway, Ultra, the remaining
containers, protected native process identities, environment and mining
configuration hashes were unchanged. No data volumes were removed. Public
Gateway readiness and native ComfyUI health returned HTTP 200; the running
Harness contains the new chat metrics, workspace cancel control and shared meter.

Evidence: `artifacts/production-release-20261027-harness-upload-controls-r1/`
and `artifacts/upload-controls-qa/`.
