# AIHUB: real GPU verification

Production: `v2026.09.22-aihub-editing.1`.
Image: `sha256:da1d90f36a143f6d159da324318979e16bc8ba90bd63a7548849704c5a2d327e`.
Release: `artifacts/production-release-20260922-aihub-editing`.
Evidence and videos: `artifacts/aihub-editing-live-20260922`.

The frozen candidate passed isolated Linux/PostgreSQL tests before installation.
The database backup was restored into an isolated container and verified before
switching Gateway. ComfyUI and the owned text executor were not restarted.
The prior production image remains available for rollback. The unrelated working
tree CSS grid change was not included.

## Actual Runs

All runs used the authorized test account and the production upload, preflight,
submission, GPU ownership and result storage paths. The inputs were previously
generated, fully clothed adult test portraits and a neutral greeting video.
The model was the installed 10Eros H3 Turbo INT8 profile, six steps. DLSS, RTX,
background removal and voice conversion were disabled to isolate H3/audio.

| Case | Job | Result |
|---|---|---|
| Original audio, paired H3 reference + T8, draft | b88a2ac97bc8202ede09bc1f | Completed, 256x352 |
| Same task without half resolution | a7555d14623ad41605d3a64d | Completed, 512x704 |
| Original audio + Sapiens, same seed as previous | 73e5ca6307c565ca007f491c | Completed, 512x704 |
| Original audio, structured H3 prompt, same seed | a28c0fa1e595073cbad9b368 | Completed, 512x704 |
| LTX standalone audio reference + T8 | 8551a4b6603de687feb044a2 | Completed, 512x704 |
| LTX with structured prompt and speech tags, same seed | 4d2261c595b47736856de7ee | Completed, 512x704 |
| Cancel a running LTX/H3 task | d54606be50223fa6d6a5d373 | Cancelled; ownership released |

## Verified

- All six videos fully decode: 124 frames at 24 FPS, 5.166667 seconds, H.264/AAC.
- Original-audio runs have a decoded mono signal correlation of 0.999744 with
  the source soundtrack. Audio/video stream-duration difference is 14.7 ms.
- LTX generated the requested English greeting, independently recovered by
  local CPU Whisper base.en: "Hello, have a lovely day." Duration difference is
  4.7 ms. The two LTX comparisons have identical decoded audio SHA-256:
  `a13f7c829b74e287ef4b8847231384d24e87d0c2904251124602c77a5f4de50a`.
- Captured actual ComfyUI graphs confirm paired original audio from node 20:2,
  standalone LTX audio from node 118:0, and separate T8 lock conditioning.
- The Sapiens comparison used the same seed as the full unmasked baseline and
  the corrected expand=28 / blur_radius=8 profile.
- Running-task cancellation was observed as running at 07:14:41 UTC, cancelling
  at 07:14:46, cancelled at 07:14:51. The five-second polling interval bounds the
  measured latency; this is not a claim of exact interrupt time.
- Authenticated Chromium playback passed for all five non-draft outputs at
  390x844 and 1440x1000: progressing playback, valid dimensions, no JS errors or
  horizontal document overflow. This emulates viewport sizes, not an actual phone.
- Final audit at 10:26:29 Moscow time: zero active generation/assistant/training
  jobs, zero active GPU work, zero mining leases, empty ComfyUI queue, no native
  DLSS workers. Miner PID 216024 was running and GPU utilization was 100%.
- No new unresolved text-inference requests were found beyond the three
  previously documented historical terminal records.

## Quality Findings

The transport and resource lifecycle passed; visual quality is not fully accepted.

1. Character replacement remained visually unconvincing on this Turbo profile.
   The source video's appearance dominated both ordinary and structured prompts.
   This is a qualitative review of generated test characters, not a face-match
   score or evidence that every H3 model/configuration has the same limitation.
2. Whole-person Sapiens inversion changed the source coat/shirt colors despite
   a request to preserve wardrobe. It must not become the default for face-only
   replacement. It changes reference pixels, not a protected final edit region.
3. The simple LTX prompt produced weak visible articulation in sampled speech
   frames. The structured six-section H3 prompt with dialogue tags produced
   visible articulation during the sentence and a closed-mouth smile afterward.
   The audio was identical between these trials. Phoneme-level lip-sync accuracy
   was not measured and must not be presented as guaranteed.

Next quality checks should compare a face-targeted SAM3 mask and the regular H3
model against the same source/seed, and retain role-specific structured prompts.
Strict unchanged-background editing still requires a final compositing pipeline.
Thirty-second generation, regular H3, SAM3 and DLSS quality were not tested here.

## Evidence

- `*-submission.json`, `*-transitions.json`, `*-result.json`: job journals.
- `*-graph.json`: actual graph inputs and seeds captured from ComfyUI.
- `*-result.mp4`, `*-frame-*.jpg`: videos and inspection frames.
- `media-report.json`: decode, audio, duration and ASR measurements.
- `playback-results.json`: ten real browser playback checks.
- `audit-*.json`: GPU ownership, queues and mining state.

No failed generation was hidden or re-submitted blindly. Two harness setup
attempts stopped before submission because of hidden/duplicate form fields;
their selectors were corrected before any GPU job was created.
