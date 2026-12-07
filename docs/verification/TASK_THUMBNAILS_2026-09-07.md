# Task Thumbnail Derivatives: Verification

Status: implemented and locally verified, including sequential database regression.
Local fixtures and isolated PostgreSQL only. Not production rollout or full
F07/D06 acceptance.

## Implemented

- Selected-page enrichment chooses retained generation stills, a first video
  frame when no still exists, exact caption assets and recorded training dataset
  snapshots. It does not load source detail or decrypt media for every list row.
- Task-scoped immutable URLs bind the owner and selected source reference. The
  byte handler checks current access before cache lookup and again before reply.
  Foreign, hidden, expired, reclassified and revoked sources cannot reuse a
  previously authorized cache entry. Referenced training snapshots follow the
  existing retention policy rather than their nominal expiry date.
- CPU-only FFmpeg creates one static PNG, contain-fit within 160px without
  upscaling, at most 128 KiB. Input is bounded at 64 MiB, decoding at 36 megapixels,
  with fixed format/codec allowlists, disabled network protocols and MOV external
  tracks, one codec process, eight-second wall timeout, five-second CPU limit and
  768 MiB virtual-memory ceiling. The final small PNG is re-encoded to remove
  ancillary metadata, including EXIF that FFmpeg otherwise propagates.
- Process-memory cache: at most 256 entries / 8 MiB, one-minute TTL capped by
  source availability, coalesced requests and 64 waiter slots. There are no
  persistent plaintext thumbnails. Materialization cleanup also handles errors
  before named return values overwrite the spool reference.
- Visible labels identify a training-dataset frame and a first video frame.
  The existing compact rows, full-image containment, lazy loading, sensitivity
  gate, image-node reconciliation, expiry, selection and actions are preserved.

## Evidence

- Real codec tests cover PNG/JPEG/WebP, MP4/WebM, EXIF and display rotation,
  non-square pixels, first-frame color, no upscaling, metadata stripping,
  oversized/deceptive files, denied remote/playlist inputs, deadline and retry.
  The photographic fixture requires more than a twofold byte reduction; no
  universal compression ratio is promised for already-small input images.
- Cache tests cover bounds, eviction, expiry during production, cancellation,
  coalescing, queue capacity, failed work and successful retry.
- Database integration tests exercise exact snapshot binding, ownership,
  effective family rights, sensitivity changes, hidden/expired media, snapshot
  deletion and materialized temporary-file cleanup, including cache-hit paths.
- Final Chromium: 74 passed, 6 intentional matrix skips, zero failures at
  390/768/1440/1920px, plus explicit 320px cases in both themes.
- Firefox and WebKit: each 38 passed, 2 intentional skips, zero failures at
  390/1440px, including explicit 320px cases. Firefox interaction tests click
  visible radio labels and assert checked state; square-size checks allow only
  subpixel rounding (`toBeCloseTo(..., 2)`).
- Final JS unit suite: 153 passed, no skips or failures. `go vet ./...` passed.
- Screenshots inspected in Chromium/Firefox and final WebKit 320px dark. Training
  covers and video posters remain distinct, labels wrap, row actions do not
  overlap media or text, and failures do not change row dimensions.
- Final all-package Go/database run passed with `-p 1`: the first
  command omitted package serialization, allowing migration tests to collide
  over their shared disposable schema. This is not a production database error.

Final result: `go test -p 1 -count=1 ./...` with `TEST_DATABASE_URL` passed in
the isolated PostgreSQL container, including database, gateway, inference, store
and real FFmpeg thumbnail tests. The non-serialized attempt is superseded.

Browser artifacts: `artifacts/task-thumbnails-chromium-labels/`,
`artifacts/task-thumbnails-firefox-final/`, `artifacts/task-thumbnails-webkit/`.
Earlier broad regression artifacts remain in `artifacts/task-thumbnails-final/`.

The temporary PostgreSQL and internal test preview were removed after the passing
run. A read-only fixture preview remains at `http://127.0.0.1:18089/preview/tasks`
(HTTP 200 checked), with source mounted read-only and no production database.
`git diff --check` passed with only existing line-ending conversion warnings.

## Remaining

Full F07/D06 acceptance, large datasets, multiple-tab load, user acceptance and
rollout remain open. F08 verification-result covers are not training-dataset
covers. Production Gateway, ComfyUI, Ollama, OpenWebUI and mining were not changed
or invoked for this implementation.
