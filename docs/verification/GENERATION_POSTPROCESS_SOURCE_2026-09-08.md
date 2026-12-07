# F09 Verified Postprocess Source

## Implemented Boundary

`mediaprobe.Decode` now provides a bounded, CPU-only full-frame and pixel admission
path, distinct from `mediaprobe.Probe`'s existing stream-metadata evidence. The
Gateway's `preparePostprocessSource` resolves the exact completed parent job and
retained media ID, uses the existing encrypted media materializer, decodes that
private copy, checks byte identity and rechecks access before returning it.

This increment is not an exposed Improve Result operation. There is no new route,
UI, persistent child job, confirmation receipt, reservation or ComfyUI upload/send.
The remaining integration in `GENERATION_POSTPROCESS_DESIGN_2026-09-08.md` still
defines full F09 completion. No production service or GPU was changed or used.

## Native Evidence

The decoder records a separate `decode_version=1` and evidence source
`completed_file_full_frame_and_pixel_decode`, including decoded frame count,
pixel count, rational FPS, opacity and geometry/cadence flags. Existing passport
stream measurements retain their original source and evidence gaps.

1. Check regular/private input framing and size, then run the existing bounded
   probe to establish coded dimensions, declared stream metadata and SHA-256.
2. Completely decode selected video frames with FFprobe. Check every frame's
   dimensions, relevant orientation/SAR tags and display matrix. Video needs
   presentation timestamps starting at zero, a strictly positive uniform tick
   interval and an explicit matching duration for every frame, including the last.
   Derive FPS from the stream time base and observed interval, then compare a
   declared average FPS when it is available.
3. Independently decode all selected video/image pixels through FFmpeg to
   RGBA64LE without auto-rotation, frame-rate conversion, audio or other streams.
   Stream the bytes into a bounded writer; retain no pixel array. Check both alpha
   bytes of every pixel, including arbitrary pipe-write boundaries. The exact byte
   count must equal the decoded frame geometry/count from step 2.
4. Check file identity/size/mtime again and re-probe/hash the unchanged private
   file. Return evidence only when the hashes and sizes agree.

No display rotation, mirroring, non-square SAR, transparency, extra image frame,
variable cadence, nonzero video timestamp origin or unknown frame duration is
silently normalized. Those inputs return an explicit unsupported result.
Unspecified SAR uses the native decoder's default square-pixel geometry.
Some otherwise constant-rate WebM files have alternating integer timestamp ticks;
these currently remain unsupported rather than being labelled uniform. This is
a conservative eligibility limitation, not a claim that every WebM is variable.

PNG framing checks chunk lengths and CRCs, requires a complete IEND with no trailing
bytes and rejects APNG animation chunks. WebP framing checks RIFF/chunk lengths,
padding and animation flags/chunks. The static native demuxers can otherwise ignore
animation and report one frame. MOV/MP4 top-level box framing rejects an incomplete
container tail even when its remaining video samples are playable. These framing
guards do not replace native decoding or claim to validate every ancillary atom.

## Bounds

- At most 512 MiB input, sides 64..4096 and at most 16 MP per frame.
- At most 450 decoded frames and 200,000,000 decoded pixels across the source.
- Video FPS 1..60 and at most 30 seconds of decoded frame intervals.
- Overall 45-second cancellation deadline. Each full native pass has fixed
  20-second CPU and 1 GiB address-space hard limits, one codec/filter thread,
  128 MiB maximum individual native allocation and no core dump.
- Fixed demuxer/codec and file/pipe protocol allowlists; MOV external/absolute
  data references disabled. The pixel pass explicitly disables hardware decode.
- At most 1 MiB frame JSON and 4 KiB diagnostics; native diagnostics are never
  returned to the caller. Only geometry/orientation/alpha-related tags are read,
  not arbitrary EXIF metadata. Pixel output is bounded by its exact expected size.
- Image/container scans are context-aware and permit at most 10,000 chunks/boxes.
- One heavy source decode per Gateway instance, fail-fast on contention. Existing
  media byte reservation and encrypted chunk/inline materialization still apply.

These are input-admission bounds, not the postprocess graph's output budget or a
GPU memory guarantee. Planning limits continue to account for output/intermediate
frames separately. A receipt/dispatcher must additionally check current policy,
output quality limits and its own quota before admission.

## Ownership And Lifetime

The source loader requires both the parent's current generation-type permission
and permission for the actual media family. Video cannot borrow image-only rights
through an old or unusual parent workflow. Parent state must be completed.
Disabled/expired accounts, revoked service/type rights, hidden/expired/deleted
media and expired content events are rejected before materialization and again
after decoding. A newer result from the same job never replaces a missing ID.

Archived size/MIME/type/hash must agree with the materialized bytes. Legacy rows
without a stored content hash may establish a new measured SHA-256; they are not
credited with a historical hash. The future quote/receipt must bind that measured
hash and the dispatcher must re-read and compare it even when the archive row's
hash is blank. Current metadata rechecks are not a substitute for that send gate.

Failures close/remove the plaintext spool and release the byte reservation and
native slot. Success transfers the private spool to the caller, which must defer
`Close`; closure is idempotent. No spool path belongs in a persisted payload or
user-visible response. Source bytes are never rewritten.

`preparePostprocessSourceWithDecoder` makes the decoder dependency explicit for
deterministic tests of post-decode races. Production always supplies the actual
native decoder. The loader rejects stream-only evidence in this path.

## Evidence And Remaining Work

Real-file tests include opaque PNG/JPEG/WebP, 8-bit and 16-bit near-opaque alpha,
rational-FPS MP4 with audio, WebM, truncated MP4, variable cadence, excess frames,
all seven nonidentity JPEG EXIF orientations, EXIF in PNG/WebP and real APNG/WebP
animations. Parser tests cover timestamp/geometry drift, display-matrix reflection,
chunk/box lengths, CRC/padding, integer overflow and arbitrary RGBA write splits.

PostgreSQL integration checks exact job/media identity, unfinished parent rejection,
family permissions, legacy hash observation, backpressure, corruption/hash mismatch,
cleanup, cancelled context, deletion without fallback and revocation after a real
successful decode. The test decoder wrapper changes the DB only after the native
result exists; this proves the final recheck, not merely initial access guards.
No new job or ComfyUI prompt is created during these checks.

Evidence gaps deliberately retained in full-decode observations:

- Audio is not fully decoded/verified. MP4 fixtures contain audio, but success
  here proves their video frames, not soundtrack integrity or sync.
- The bytes ComfyUI will actually load have not been uploaded or inspected. An
  immutable namespaced materialization/upload contract and final hash check remain.

Persistent quote/child/lineage, confirmation/fence, own quota, shared dispatch,
component-file inspection, intended output-sink filtering, inherited sensitive
content handling, UI and actual GPU output acceptance remain required. The source
decoder alone does not complete F09 or authorize rollout.

## Completed Local Verification

- Full `go test -p 1 -count=1 ./...` passed with a dedicated PostgreSQL16 tmpfs
  database. After the final family-rights/legacy/16-bit cases, targeted `-race`
  tests for source admission and the complete decoder passed with that database.
- Final `go vet ./...` passed. The ten-second container-parser fuzz run passed
  88,378 executions without a failing input. This is bounded fuzz evidence, not
  exhaustive validation of all media/container variants.
- Original stream-measurement tests continued to pass; no cache evidence was
  relabelled as full decode. Formatting and tracked whitespace checks passed.
- Database `gateway-f09-source-db-20260908` and its dedicated network
  `gateway-f09-source-tests-20260908` were removed after tests. All test processes
  completed. No UI/browser run was needed for this non-UI increment, and no GPU,
  ComfyUI upload, production modification or release is claimed.
