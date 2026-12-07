# DLSS Quality Tuning, 2026-09-21

## Diagnosis

The activation smoke test was only 256x352, despite choosing a 720 maximum-long-
edge setting. Half-resolution mode reduced the actual 512x704 base by another
factor of two in each dimension. This was a functional smoke test, not an
adequate quality demonstration. Half-resolution was also enabled by default in
the manifest and template, inside a collapsed advanced section.

The existing DLSS profile used Natural style, strength 0.7, local structure 1.5
and local tone 1. It softened an already limited input. The installed upstream
[recommended-settings notes](https://github.com/Blueforcer/ComfyUI-DLSS5-Enhancer#recommended-settings)
also distinguish material reconstruction from edge sharpening and describe the
Natural style as a softer look. No runtime binaries were replaced for this fix.

## Controlled Comparison

Used the same 48 consecutive decoded frames (512x704) from the existing
unprocessed `full-workflow-test-20260920/video-h3.mp4`. No H3 resampling between
variants. Every variant proved native feature-18 execution. Output encoding was
H.264 CRF 17 for all comparison clips; metrics were calculated before encoding.

| Profile | Mean Laplacian variance / input | Mean absolute RGB change |
| --- | ---: | ---: |
| Current Natural 0.7, structure 1.5, tone 1 | 0.8704 | 6.8323 |
| Neutral 0.4, structure 1.5, tone 1 | 0.9778 | 5.3669 |
| Neutral 0.5, structure 2, tone 0.5 | 0.9756 | 5.7933 |
| Neutral 0.7, structure 2, tone 0.5 | 0.9965 | 7.8469 |

These are detail-retention diagnostics, not a perceptual quality score. Noise
and ringing can also raise Laplacian variance. Visual comparison of identical
frames was used alongside these numbers; higher strength changed the face/look
more. Selected the 0.5 neutral/detail profile as a restrained default.

Artifacts: `artifacts/dlss5-activation-20260921/quality/`. The comparison paused
Gateway admission and mining only after all queues were idle, then restored both.
Native probe exit 0, no remaining worker; elapsed maintenance window about 37 s.

## Changes

- New requests use full selected base resolution; draft half-resolution is opt-in.
- The draft checkbox is visible directly below AIHUB mode selection for video
  and photo-to-video; hidden for carousel and ordinary workflows.
- Existing saved choices are preserved, including explicit half-resolution and
  manually chosen DLSS strength. No user drafts or job records were rewritten.
- DLSS defaults: strength 0.5, neutral style, structure 2, tone 0.5, model M,
  skin structure 2, automatic mask on, 1x dimensions. Verification/cancellation
  and memory limits remain unchanged. DLSS is still opt-in.
- Workflow manifest version 7. Only six scoped production source/test files
  differ from the frozen DLSS.1 release.

## Verification Status

Targeted AIHUB Go tests and 12 Playwright checks at 390/768/1440/1920 px passed.
The browser tests cover full-resolution defaults, saved explicit draft mode,
new strength default, round trips and exclusion from inactive workflows.
Full isolated-database tests passed for gateway (123.7 s), store (43.8 s),
moderation, thumbnails and config. Release evidence is recorded in
`artifacts/production-release-20260921-dlss2`.

## Production Result

- Deployed `v2026.09.21-dlss.2`, tag `ai-gateway-ready:20260921-dlss2`.
- Image: `sha256:a80c9d3ba600efd705760489fb6e3c797082001b5b7d8e475bfa6abdbe89501e`.
- Verified database backup by restoring to an isolated database before release.
- Only Gateway was recreated. ComfyUI and the owned text executor were not
  restarted. CPU moderation image and health were preserved.
- Authenticated production generation: job `f99cc57bff4712d5b7b27c80`, ComfyUI
  prompt `1d666561-df0c-488a-9cc1-76c7167b9b2f`, media 364; completed in 98 s.
- Selected 1080 preset, full resolution, DLSS strength 0.5, native H3 audio.
  Actual output: 800x1056, 124 frames, 5.166667 s, H.264 with AAC audio.
- ComfyUI history confirms Default style, structure 2, tone 0.5 and mandatory
  neural-rendering verification. The native log confirms feature-18 execution.
- Browser playback passed at 390x844 and 1440x1000: frames advanced, canvas
  pixels changed, full dimensions decoded, no media errors.
- Inspected the full-size frame at 2 s and production settings screenshots.
  Hair, skin texture and clothing folds are visible; the draft control is
  visible and unchecked. The separate controlled comparison above isolates
  DLSS profile effects; this new generation alone is not a controlled A/B.
- Final check at 08:56:40 MSK: Gateway and moderator healthy; GPU work 0,
  generation jobs 0, mining leases 0, ComfyUI queue empty, native workers 0.
  Mining resumed automatically (PID 168084); GPU utilization 100%.
- Rollback remains `ai-gateway-ready:20260921-dlss1`. No runtime binaries or
  saved user settings were changed by this quality release.

Artifacts include `dlss-smoke.mp4`, `dlss-frame.png`, `media-probe.json`,
`playback-results.json`, `final-verification.json`, `comfy-history.json`,
`production-ReShade.log` and the release manifests. The final verification
script's JSON object indexing was corrected locally after its first readback;
the subsequent full verification passed without another generation.
