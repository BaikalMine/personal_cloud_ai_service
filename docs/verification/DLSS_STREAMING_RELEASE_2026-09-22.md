# Streaming DLSS production verification

Release: `v2026.09.22-dlss-stream.1`. AIHUB manifest version: 9.

## Implementation

- AIHUB video with FG or neural rendering now ends in `GatewayVideoStream`.
- The node uses the installed RunningHub `interpolate_stream_from_source` API.
  Interpolation stays native; RIFE is not substituted.
- Source and intermediate video use lossless FFV1 temporary files. The final
  H.264 encode applies the selected CRF once, after FG, NR and optional RTX.
- Intermediate FG cascades use the installed plugin's disk-backed transport.
  The Gateway adapter does not construct an expanded float32 IMAGE batch.
- For N input frames and multiplier M, the final M-1 tail samples hold the last
  frame. Output has exactly N*M frames at 24*M FPS, preserving source duration.
- Audio is encoded to AAC, padded or trimmed to video duration. Short audio does
  not truncate video. Publication requires matching dimensions, frame count,
  frame rate, and audio duration; then the partial file is renamed atomically.
- FFmpeg operations use cancellation-aware Windows process guards. Native FG/NR
  reuse the previously installed guarded workers. Temporary files are removed
  on success and cancellation.
- Still-image carousel retains its existing processing path.

## Limits And Scope

The former 512-million expanded-pixel restriction no longer applies to streaming
AIHUB video. Source decoding is still limited to one billion pixels; an output
frame is limited to 16,777,216 pixels and the native dimensional bounds. Temporary
disk capacity is checked before processing with conservative headroom.

This is bounded-memory *postprocessing*, not a streaming VAE decoder. ComfyUI
still holds the generated source IMAGE tensor. Long/high-resolution generation
can therefore still require substantial RAM/VRAM. Reference-duration video remains
limited to 30 seconds by the existing generation contract. RTX cancellation is
checked between native calls, not by forcibly interrupting an in-process kernel.

## Verification

- Five Python regression tests passed: round-trip video, short/long audio,
  missing audio rejection, frame count mismatch, blocked process cancellation,
  and schema consistency (some checks share a test).
- Full frozen-source server suites passed: moderation, gateway, store,
  thumbnail, config; gateway command compiled successfully.
- Native short tests: FG 2x/3x/4x, FG+NR, FG+RTX. Exact audio/video duration.
- 768x1408 synthetic input, 264 frames: 11 seconds at 96 FPS (4x), 54.1 seconds
  processing, peak sampled process-tree RSS 3,791,757,312 bytes.
- 768x1408 synthetic input, 720 frames: 30 seconds at 48 FPS (2x), 62.5 seconds
  processing, peak sampled process-tree RSS 1,713,524,736 bytes.
- These memory samples use a repeated synthetic input view and do not include
  the RAM cost of generating/retaining a full distinct source IMAGE batch.
- Cancellation triggered inside native FG stopped in 0.375 seconds; temporary
  files were removed, native workers exited, mining restored.
- Installed node registered through ComfyUI object_info after one idle restart.
- Production generation `fb578939da025c048c83aca1` completed in 41 seconds with
  Turbo H3, FG 2x, NR enabled and RTX 2x. Actual output: 512x704 H.264, 248 frames,
  48 FPS, 5.166667 seconds. AAC audio duration: 5.166656 seconds.
- Authenticated playback passed at 390x844 and 1440x1000; no page errors.
- After production generation: active generation count 0, GPU-work lock count 0,
  mining lease count 0, no native DLSS workers. SRBMiner restarted automatically;
  nvidia-smi reported 100% GPU utilization.

## Release Evidence

Native tests, installation manifest, rollback journal, sample videos, and browser
checks: `artifacts/dlss-stream-20260922/`.

Frozen Gateway source, full test log, image identity, verified database backup,
and deployment journal: `artifacts/production-release-20260922-dlss-stream/`.
Previous Gateway image `ai-gateway-ready:20260921-upload2` is retained for rollback.
No database schema change. Gateway deployment did not restart PostgreSQL, the
text executor, or the moderator. Existing native DLSS plugin files were unchanged.
