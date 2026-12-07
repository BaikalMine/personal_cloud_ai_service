# AIHUB full candidate GPU runs, 2026-09-22

Verdict: two complete model graphs produced valid video files. Quality acceptance
and production readiness are NOT established. No production release was made.

## Scope and Inputs

Candidate graphs exported by TestAIHubExportLiveCandidate with seed 424242,
GalaxyAce and all other optional LoRAs absent, base 384x704, output 768x1408,
RTX 2x, FG 2x, NR enabled with strength 1. H3 is the installed 10Eros TURBO
hybrid beta5 INT8. Five-second request rounds to 124 H3 frames and 248 output
frames (48 FPS, 5.1667 seconds).

Inputs are neutral test assets: portrait-2.png from full-workflow-test-20260920
and live.mp4 from dlss-stream-20260922. Copies, exact graph JSON and all outputs
are in artifacts/aihub-full-candidate-20260922/.

- video: portrait plus video reference, original soundtrack, no mask/rembg.
- photo: portrait plus separately generated LTX 2.5 INT8 audio using the local
  Gemma encoder. H3 audio-reference conditioning and T8 were off. This does NOT
  test audio-conditioned lip synchronization.

The graphs ran through the installed ComfyUI PromptExecutor with candidate node
classes injected only into the isolated process. This was NOT a browser/Gateway
submission or an original-author-versus-candidate A/B. Original workflow unchanged.

## Results

| Scenario | Model graph time | Decoded frames | Duration | Audio |
| --- | --- | --- | --- | --- |
| Video reference | 225.078 s | 248 | 5.1667 s | Original audio correlation 0.9999983 |
| Photo + LTX | 241.781 s on successful retry | 248 | 5.1667 s | Generated, non-silent |

Both outputs are H.264/AAC at 768x1408. Every frame decoded. Audio/video durations
agree within 0.1 seconds. First/last-frame pixel differences confirm non-static
outputs but do not prove correct motion or identity transfer. Temporary streaming
files were removed.

CPU Whisper base.en, using the already cached model, recognized:
- Video: "Hello, have a lovely day."
- Photo + LTX: "Hello, have a lovely day. Quiet room tone, no music."

The latter indicates that delivery instructions may have become spoken text;
manual listening remains useful because ASR is not ground truth. Audio prompt
formatting needs a controlled test separating dialogue from sound descriptions.

The first-frame comparison (comparison.jpg: video source, identity portrait,
candidate output) shows inaccurate identity/hair transfer. Preserved scenery and
clothes do not establish successful replacement. Lip synchronization is unverified.

## Failure and Retry

Attempt 1 loaded all installed custom packages. Video succeeded; the photo branch
terminated in torch_cpu.dll with Windows exception 0xc0000005 (14:46:11 local).
The guard restored mining and Gateway. No dangling GPU work remained.

Attempt 2 restricted imports and was rejected before execution because beta57
was unavailable. Attempt 3 added its existing RES4LYF dependency and completed
the photo graph with ComfyUI-LTXVideo and the two existing DLSS packages.

Root cause of the native crash is NOT proven. No DLL/dependency replacements or
production fixes were applied. The isolated runner used CLASSIC caching, unlike
the normal ComfyUI RAM_PRESSURE default. A working set near 100 GB was observed.
Production-equivalent cache-policy and full-package stability testing remain open.

## Recovery

Final audit at 14:56:08 local:
- Generation, GPU work, assistant, training and mining leases: all zero.
- ComfyUI running/pending queue: both zero.
- No native DLSS workers remained.
- Miner PID 70940 running; GPU utilization 100%, 6369 MiB used.
- Gateway healthz returned ok; production image unchanged.

Guard journals: probe-1.result.json, probe-2.result.json, probe-3.result.json.
Media measurements: media-report.json. Detailed histories: video-result.json
and photo-result.json. Final service audit:
artifacts/aihub-editing-live-20260922/audit-parity-full-final.json.

## Release Gates Still Open

1. Improve and measure replacement identity and motion retention.
2. Separate LTX dialogue from non-spoken audio directions.
3. Verify audio-reference/T8 lip-sync configuration independently.
4. Reproduce stability with production-equivalent initialization/cache settings.
5. Run controlled author/candidate comparison, carousel and long-duration cases.
6. Only then coordinate the native-node and Gateway release.
