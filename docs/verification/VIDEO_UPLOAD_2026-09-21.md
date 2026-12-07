# Video upload integrity

The attached original is a valid 15,248,160-byte HEVC/AAC MP4, duration
10.9865 seconds. The failed studio copy contains exactly its first 9,787,865
bytes. Its stored SHA-256 matches the multipart input fingerprint. This proves
truncation precedes the ComfyUI storage step, but does not identify whether the
device file provider, selected local copy, or browser caused it.

The complete original was uploaded through the authorized workflow-test session
to production: upload HTTP 200, preview HTTP 200, source duration 10.986 seconds,
preview 1,415,454 bytes. No generation was submitted. Isolated CPU tests also
successfully produced the storyboard and preview from this original.

Changes:
- Device uploads declare File.size; the server rejects a mismatch before storage.
- MP4/MOV video uploads are checked incrementally for complete top-level boxes
  and a moov box, without buffering the video or relaxing decoder limits.
- Assistant errors distinguish invalid media, resource limits and unsupported
  codecs. Native filenames and diagnostics are not returned to clients.
- Corrupt H.264 packet errors take precedence over incidental AAC whitelist
  probe warnings when classifying failures.

Regression coverage includes split box headers, extended sizes, truncated payloads,
missing moov, declared-size mismatches, and opt-in checks of the retained original.
The original source and existing uploaded files are not overwritten or repaired
in place. Missing bytes cannot be recovered by disabling decoder validation.

Release candidate: artifacts/production-release-20260921-upload1.
See its build and deployment journals for publication status.

Published v2026.09.21-upload.1. Post-release authenticated checks: partial bytes
with full declared length rejected HTTP 400; same partial bytes with matching
declared length rejected HTTP 400; complete original accepted HTTP 200 and
preview returned HTTP 200 with source duration 10.986. ComfyUI, executor,
PostgreSQL and miner process were unchanged. All release server suites passed.

## Follow-up: error propagation

Upload.1 did not solve the visible error path: proxy.go replaced validation
messages with plain-text generic errors, and the preview player claimed the
source was saved even when upload failed. This was missed by status-only tests.

Published v2026.09.21-upload.2 returns only explicitly typed safe validation
errors as JSON and displays fallback errors without claiming storage success.
Authenticated production checks assert error text, not merely HTTP status.
The mobile-viewport browser test uses the actual video file input, shows the
specific partial-file error, replaces it with the complete original, and asserts
decoded video dimensions and advancing playback time. Zero generation submissions.
Screenshots: production-release-20260921-upload2/mobile-partial.png and
mobile-preview.png. This emulates a mobile viewport, not the user's Android device.
