# AIHUB Reference Duration

Production release: `v2026.09.21-aihub.5`, deployed 2026-09-21 03:11 MSK.

## Behavior

- AIHUB video-to-video has an opt-in reference-duration checkbox. Manual duration remains available when it is off.
- The server validates upload ownership and measures the source video with the bounded Linux media probe. Client-provided frame counts are not accepted.
- The whole reference is used from time zero. The output is rounded to the nearest frame at 24 FPS, without speed changes.
- H3 generates its required aligned frame count. `ImageFromBatch` trims before RTX processing. `TrimAudioDuration` trims after optional voice conversion for native H3, source audio and LTX branches.
- Supported duration is 5 source-output frames through 15 seconds. Unavailable metadata and out-of-range sources produce explicit errors instead of silent fallback.
- The flag survives drafts and repeat recipes through the workflow manifest. Audit metadata records the output frame count and duration.
- Ordinary MiniMax and the photo/carousel modes retain their existing duration behavior.

## Verification

- All AIHUB Go tests passed, including frame calculations, model-node schema validation, all three audio sources, trim ordering, invalid modes, forged frame counts and foreign uploads.
- Full frozen Linux candidate tests passed: gateway, promptassistant, thumbnail, inference, mining, store, config and gateway build. Store tests used an isolated PostgreSQL instance.
- 471 JavaScript unit tests passed.
- Browser runs: 28 AIHUB checks passed; a further 38 duration/upload/draft/navigation checks passed, with 6 existing duplicate-viewport skips. Chromium covered 390, 768, 1440 and 1920 pixel widths. Firefox and WebKit were not available.
- Mobile and desktop screenshots were inspected for layout and text fitting.
- The actual supplied HEVC MP4 passed the Linux probe test: about 7.608667 seconds, mapped to 183 output frames / 7.625 seconds.
- Authenticated production preflight passed with that source. The server validated the complete graph against installed ComfyUI nodes. The checkbox and uploaded reference survived a page reload.
- The test account had an unrelated legacy draft referencing an unavailable model. Its explicit conflict-resolution action was used to keep the new test form; no user draft was changed.
- No new GPU generation was launched. End-to-end rendered duration is therefore not claimed as measured by this release verification.

## Deployment

- Image: `ai-gateway-ready:20260921-aihub5-r2`.
- Digest: `sha256:49fe40582cc69b740e434db098951ffbd59786186f0086ffcc99dec5c2d52c51`.
- Base: `ai-gateway-ready:20260920-aihub4-r2`.
- Source allowlist, frozen hashes, tests, build and deployment journals: `artifacts/production-release-20260921-aihub5-r2/`.
- Empty-queue checks passed before and after stopping Gateway. A private database backup was restored into an isolated container and verified before rollout.
- Schema remains 95. ComfyUI, the owned inference executor, PostgreSQL and external Ollama were not restarted.
- Miner PID 163160 and start time remained unchanged. Post-release RTX 5090 utilization was 100%, approximately 489 W.
- Motion transfer, face/lip tracking and DLSS were not changed by this release.
