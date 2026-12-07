# Harness Large Uploads

Production release: `20261027-harness-large-upload-r1`.

## Changes

- Gateway accepts raw binary POST bodies up to 512 MiB only on the native
  chat attachment route and the new workspace upload route. Other Harness
  requests retain their 64 MiB ceiling; model request limits are unchanged.
- Workspace uploads stream directly from the browser Blob through an XHR
  transport to a temporary server file. No complete-file base64 conversion
  or in-memory request aggregation is used. Byte progress is localized.
- Completed files are published exclusively, without overwriting existing
  files. Session/workspace boundaries and symlink restrictions are retained.
  Failed, truncated, cancelled and oversized streams remove temporary files.
- Legacy JSON/base64 uploads retain their separate 20 MiB limit. The agent
  HTTP API's legacy JSON file upload and image-processing limits are unchanged.

## Verification

- Full pinned Gateway tests passed, including two streamed 500 MiB requests
  through the reverse proxy and route-specific size limits.
- All 60 pinned Harness tests passed, including streaming storage integrity,
  truncation, cancellation, unsafe paths, conflict handling, Blob transport,
  progress events and HTTP error presentation.
- An isolated Harness using a synthetic model accepted a 524,288,000-byte
  native chat attachment and a workspace upload of the same size over HTTP.
  The workspace download matched the expected SHA-256. No GPU calls occurred.
- The initial optional browser-navigation diagnostic could not select an
  empty synthetic chat. This was not an upload failure; no completed mobile
  progress visual check is claimed. The standalone HTTP test was rerun
  successfully and its receipt saved separately.
- The QA container was removed by verified immutable identity and ownership
  label. Its test files used tmpfs; no production content was inspected.

## Deployment

Only Gateway and Harness were recreated after idle checks. The other service
identities, native process creation times, environment and mining configuration
hashes were verified unchanged. No model files or data volumes were removed.
Production readiness and ComfyUI health returned HTTP 200. The running Harness
contains the streaming route, 512 MiB limit and localized progress client.

Evidence: `artifacts/production-release-20261027-harness-large-upload-r1/`
and `artifacts/harness-large-upload-20261027/report.json`. The production
Compose backup is under `C:/ai-access-gateway/backups/20261027-harness-large-upload-r1`.
