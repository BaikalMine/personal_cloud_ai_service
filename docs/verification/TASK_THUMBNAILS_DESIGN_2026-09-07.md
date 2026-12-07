# Task Thumbnail Derivatives

Status: implemented and locally verified, including database regression.
See [verification](TASK_THUMBNAILS_2026-09-07.md).
Extends existing F07/D06 previews and GPU rows, not acceptance of the whole plan.

## Implementation Checkpoint

The bounded FFmpeg codec, memory cache, selected-page query, task byte endpoint,
immutable URL adapter and labelled fixtures are implemented. Browser acceptance
and unit evidence are recorded in the verification document above. Tests use real
FFmpeg 8.1.2; video rotation fixtures use `-display_rotation` because the old
`rotate` metadata tag did not create a display matrix with this version.

The endpoint rereads account permissions, ownership, family, classification and
retention before cache access and before reply. Training uses the recorded hash
and first retained included snapshot asset. Five-minute list validity is a refresh
bound, not nominal snapshot expiry: referenced snapshots remain retained.

The media materializer captures its spool before error returns overwrite named
return values, and rejects declared-size overflow before writing. The final small
PNG is re-encoded because FFmpeg can retain EXIF despite `-map_metadata -1`.

No production service or real GPU was changed. The isolated test image is
`ai-gateway-thumbnail-tests:20260907`, from `scripts/thumbnail.Dockerfile`.
The full F07/D06 scope remains open.

## Product Meaning

- Keep the existing 36/44px contain-fit image slot, lazy loading, theme roles,
  sensitivity controls, row selection and independent actions.
- Generation preview: a retained output still, or a real first video frame when
  no still exists. Do not load/play the original video in a list row.
- Caption preview: the exact original asset recorded by that caption job.
- Training cover: a frame from the exact immutable training dataset snapshot,
  explicitly labelled as a training-dataset frame, never a generated LoRA test
  result. Do not substitute the current editable dataset or an unrelated frame.
  F08/D07 verification-result thumbnails remain a separate requirement.
- Absent, expired, inaccessible or unsupported sources retain their semantic
  icon. Do not fabricate an image or weaken source permission/retention rules.

## Source and Byte Contract

Extend `internal/store/task_preview.go`'s single selected-page enrichment query
to cover video-only generations and recorded training snapshots. Keep the list
read free of manifest decryption, per-row source detail reads and executor calls.

Add a task-scoped thumbnail GET endpoint with explicit kind, source identity and
immutable preview reference. A changed selected media/snapshot reference must
change the URL, so existing image-node reconciliation notices it. Independently
resolve owner, effective family permission, sensitivity and current retention on
every byte read, including cache hits. Unknown/foreign sources are indistinguishable.
Revalidate before sending a newly produced derivative. Return private/no-store
image bytes with nosniff and same-origin resource policy; no original-file redirect.

Reuse existing encrypted media/asset materialization and guaranteed temporary
plaintext cleanup. For training, decrypt only the selected snapshot manifest in
the byte path, bind its recorded hash and choose its first retained member with
owner checks. Snapshot retention follows existing store semantics: snapshots
referenced by training jobs may outlive their nominal expires_at and remain
available until explicitly deleted. Never select a current dataset as fallback.

## Derivative Engine

Use a proven CPU codec engine, FFmpeg, for still and video derivatives, preserving
actual orientation and aspect ratio. Verify EXIF/display rotation with real tests;
do not assume decoder behavior. Add FFmpeg to the Gateway container target only,
not the inference worker. Do not deploy/restart production during this work.

Proposed bounds: one codec process at a time, a short wall-clock deadline and CPU
limit, explicit virtual-memory ceiling, bounded input materialization and at most
128 KiB encoded output. Derivatives fit within 160px without crop or upscale and
contain no source metadata. Use fixed arguments and forced demuxers/decoder
allowlists based on accepted media types. Disable hardware acceleration and all
network protocols; MOV external data references and absolute tracks stay disabled.
Any shell used to impose resource limits must be a fixed literal wrapper using
positional arguments, never source-string interpolation or user-controlled code.

Use a bounded process-memory cache (no persistent plaintext derivative files),
short TTL capped by source availability, owner-bound immutable keys and coalesced
same-key production. A cache hit is not authorization. Expired/evicted entries
must not grow without bound, and failed/cancelled work must release slots and
temporary files. Source state and GPU admission are unaffected.

FFmpeg references: [codec limits and decoder allowlists](https://ffmpeg.org/ffmpeg-codecs.html),
[format selection and MOV external-track controls](https://ffmpeg.org/ffmpeg-formats.html).

## Existing Integration Points

- `internal/store/task_preview.go`, `internal/domain/task.go` and
  `internal/gateway/tasks.go`: selected-page references and preview adapter.
- `internal/gateway/content_media_storage.go`: `materializeContentMedia`,
  `materializedContentMedia.Close`, authenticated encrypted chunks and temp spool.
- `internal/gateway/lora_dataset_storage.go`: materialize a dataset asset with
  chunk AAD, size/hash validation and cleanup. Existing uploads allow 24 MiB and
  32 megapixels; image-reference code already uses a 36-megapixel decode ceiling.
- `internal/store/lora_dataset.go`: recorded snapshots/asset refs and retention;
  `decodeLoraDatasetManifest` handles encrypted manifest decoding.
- `internal/gateway/types.go`, `app.go`, `media_observability.go`: bounded service
  lifetime, download slots and existing in-process media memory accounting.
- `internal/gateway/static/tasks.js`: stable preview nodes, no-fetch sensitivity,
  local expiry, 30-second media refresh and fallback icons.
- `cmd/ui-preview/tasks.go`: read-only task/media fixtures; existing preview runs
  on localhost port 18088, separate from production.

## Required Evidence

Real derivative bytes, dimensions, orientation and substantial size reduction;
first video frame without animation/audio; exact recorded training snapshot;
owner/family separation, source expiry/hiding/classification changes on cache hits,
changed reference URLs, corrupt/oversized/deceptive files, denied network/playlist
inputs, timeout/cancellation, cache and slot bounds, tempfile cleanup and retry.

Extend existing store preview integration, adapter, browser preview and task/GPU
regressions. Verify pixels and screenshots in both themes at 320/390/768/1440/1920px,
including Firefox/WebKit on representative task flows. Test only isolated temporary
databases, codec containers and fixture servers. Preserve production Gateway,
ComfyUI, Ollama, OpenWebUI, mining and real GPU execution.
