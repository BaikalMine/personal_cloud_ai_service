# DLSS Activation, 2026-09-21

## Production

Released `v2026.09.21-dlss.1` at 07:54 MSK. Image:
`ai-gateway-ready:20260921-dlss1`,
`sha256:08f7d3573f07502cbde11a860c3caaae9bc547acbc0de13cfa133f645d123f54`.

Built from the frozen moderation.1 release plus 11 explicit DLSS source/test
files. Unfinished model catalog, assistant-reference and layout work is excluded.
Database schema remains 95. The database backup was restored to an isolated
temporary PostgreSQL container and row counts checked before switching Gateway.
The CPU moderator, PostgreSQL and owned text executor were not replaced.

## Scope

- AIHUB photo-to-video, video-reference and photo-carousel modes.
- Processing settings: opt-in `DLSS 5`, strength 0.1-1, default 0.7.
- Native 1x dimensions; optional RTX upscaling runs after DLSS.
- Existing native/original/LTX audio connections remain unchanged.
- Settings persist in drafts, saved jobs and repeated requests.
- Mandatory feature-18 verification. No silent plain-upscale fallback.
- Bounded frame batch: at most 512 million output pixels before optional RTX.
  This bounds the node's float32 output batch to roughly 6 GiB, not total RAM.

This is the user-approved community implementation, not an official NVIDIA
distribution. Runtime hashes and unsigned-component details remain in
`DLSS_COMMUNITY_INSTALL_2026-09-21.md` and its artifact manifest.

## Native Worker Protection

Local reproducible patch: `integrations/comfyui_dlss_guard/guard.patch`, pinned to
Blueforcer commit `796ed5927a202ba50b5c929cd08e16b365041162`.
The worker and descendants belong to a Windows KILL_ON_JOB_CLOSE job.
Handshake/frame/drain deadlines are 90/30/65 seconds. ComfyUI cancellation is
watched while blocked in pipe I/O. Model caches are unloaded before native D3D12.

Five lifecycle unit tests passed. The real native runtime completed five 512x512
frames with feature-18 proof. Cancellation during real native frame processing
completed in 0.297 seconds and left no worker process. A separate parent-process
termination test confirmed child containment. Those are native lifecycle tests,
not a claimed full H3 cancellation benchmark.

ComfyUI was restarted only after draining queues. New process: 155756. The first
registration check misread a JSON string response; both DLSS node schemas were
then read correctly and captured. Gateway was restored by the restart script's
finally block. Existing RH-DLSS5 and its runtime were not changed.

## Verification

- Full frozen-source Go tests passed for gateway, store (isolated PostgreSQL),
  moderation, thumbnail, config and gateway command.
- Graph/schema tests cover all three modes, optional RTX, unchanged audio,
  default-off behavior, memory limits and persisted form replay.
- 12 Playwright checks passed at 390, 768, 1440 and 1920 pixels. Screenshots
  checked at mobile and desktop sizes. No horizontal overflow; hidden DLSS
  parameters are not submitted by ordinary workflows.
- Real authorized test-account job `a60a9ae09740a90150356c6b` completed in 44 s.
  Comfy prompt: `a78cc2b4-0f69-4b44-9471-f1d625236899`.
- 10Eros Turbo, one clothed adult portrait, 6 steps, half-resolution smoke test.
  DLSS verified on all 124 frames; Comfy execution took 30.31 s.
- Output media 363: H.264 256x352, 124 frames, 5.166667 s; AAC stereo 32 kHz,
  5.152 s. Native H3 audio was exercised; original/LTX audio wiring was covered
  by graph tests, not an additional end-to-end audio generation this release.
- After completion: zero active GPU work, zero mining leases, zero active
  generation jobs; miner PID 70940 running, GPU utilization 100%.

Artifacts: `artifacts/production-release-20260921-dlss1` (source manifest,
tests, verified backup, release journal, preflight, saved output, Comfy history,
fresh ReShade proof and browser playback results). The output uses intentionally
small smoke-test dimensions and is not a claim of production-quality tuning.

Rollback: restore the previous Gateway image
`ai-gateway-ready:20260921-moderation1` after draining active work. The additive
Comfy nodes can remain installed. Do not overwrite or downgrade the moderator.
