# Video Reference Preview and 30-Second Matching

Release `v2026.09.21-aihub.6` deployed on 2026-09-21 at 04:18 MSK.

## Diagnosed Problems

- Production CSP had no `media-src` directive. Both H.264 and HEVC local blob previews failed with a confirmed `media-src` security violation.
- With the policy corrected in a controlled browser test, the supplied HEVC played audio but exposed no decoded video dimensions. Codec fallback was needed in addition to the CSP fix.

## Changes

- Added only `media-src 'self' blob:`. Script/object restrictions remain unchanged.
- Unsupported video references receive an authenticated, CSRF-protected CPU-generated H.264/AAC preview. The original upload and generation input are unchanged.
- Preview generation uses the existing owned-upload validation and bounded temporary download, two shared processing slots, a memory reservation, fixed demuxer/codec/protocol allowlists, explicit CPU-only processing, native CPU/address-space limits, and request cancellation.
- Browser copies are at most 640 pixels per edge, 24 FPS, 30 seconds and 16 MiB. They are not persisted on the server. Source video duration is returned separately when available, so truncated preview duration is not used as reference duration.
- The player cancels stale preview requests on source replacement/removal and releases object URLs. Failed preparation has an explicit retry action.
- Reference-duration matching now accepts up to 30 seconds / 720 output frames. Manual AIHUB duration remains limited to 15 seconds. H3 generation uses aligned frames and trims video/audio as before.
- Prompt-assistant storyboards accept the complete 30-second reference. Fragment playback uses the whole clip from zero when duration matching is enabled.

## Verification

- Actual HEVC conversion passed on Linux in approximately 1.6 seconds, producing H.264 video and AAC audio.
- Synthetic 31-second input exercised the bounded preview path. A 30-second storyboard passed and a longer storyboard was rejected.
- Go tests cover CSP restrictions, method/CSRF/foreign-upload rejection, manual duration limits, frame alignment, 720-frame H3/LTX schemas and all audio branches.
- Full frozen Linux candidate tests passed for gateway, promptassistant, thumbnail, inference, mining, store and config. PostgreSQL tests used an isolated instance.
- 472 working-tree JS tests and 458 frozen-candidate JS tests passed. The candidate excludes unfinished model-library changes, including their additional test files.
- Chromium UI: 32 AIHUB/preview tests and 34 upload/draft/navigation tests passed, with six existing duplicate-viewport skips. Covered 390, 768, 1440 and 1920 pixel widths. Real canvas pixels were nonblank and changed during playback. Mobile and desktop screenshots were inspected. Firefox/WebKit were not available.
- Authenticated production smoke: supplied HEVC rendered at 360x640 with advancing playback, changing decoded pixels and no media error. A real 30-second H.264/AAC reference passed server preflight. Its source and matching flag survived draft reload.
- No new GPU generation was launched. Thirty-second GPU rendering, memory consumption and output quality were not measured. This extends beyond the approximately 5-15 second training range described by the installed H3 node.

## Deployment

- Tag: `ai-gateway-ready:20260921-aihub6`.
- Digest: `sha256:f4d9ba5fed50962e95b4694d551ac4350aa3db28e2c8a1655d4a7c45cc5b08f7`.
- Base: `ai-gateway-ready:20260921-aihub5-r2`.
- Source hashes, allowlist, test logs, browser evidence and deployment journals are in `artifacts/production-release-20260921-aihub6/`.
- Common `app.go` was taken from the production baseline and patched only for CSP; unfinished model-library registration was not deployed.
- Empty-queue checks, private database backup and isolated restore verification passed. Schema remains 95.
- Only Gateway restarted. ComfyUI, PostgreSQL and the owned executor remained unchanged. External Ollama was not restarted.
- Miner PID 163160 retained its original start time, 2026-09-20 21:12:53 MSK.

Motion transfer, lip tracking and DLSS are outside this release.
