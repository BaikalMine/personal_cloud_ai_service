# AIHUB Photo Video Production Release

## Deployment

- Deployed 2026-09-20 at 18:32:46 Europe/Moscow.
- Version: `v2026.09.20-aihub.2`.
- Image tag: `ai-gateway-ready:20260920-aihub2-r2`.
- Image: `sha256:5f3b7d5cf1aba4220bf6038717d7c71f85422b9ce3c79af0e47c7844258bc48e`.
- Base: frozen production `20260920-aihub1`, with only six explicitly selected source files replaced.
- Database schema remains 95; no migrations or model-manager changes.
- Gateway alone was recreated. ComfyUI PID 51964, the owned executor, PostgreSQL, miner PID 193684, and external Ollama PIDs 53516/343188 were preserved.
- Backup was restored to a disposable network-isolated database and checked before activation.
- Readiness after activation: ready=true, degraded=false. Five public HTTPS asset hashes match the frozen source.
- Evidence: `artifacts/production-release-20260920-aihub2-r2/`.

## Behavior

- New `photo` mode: 1-9 photo references, no video input, H3 video with H3 or LTX audio.
- Photos are REF2VA content/identity references, not guaranteed exact first frames. This is not a separate full LTX image-to-video pipeline.
- Optional LTX prompt enhancement, T8, Seed-VC and first-photo background removal are supported by the photo graph and schema validation; real-GPU acceptance coverage is tracked separately below.
- Original-video audio and video masks are rejected for photo mode. A retained video cannot enter submission, preflight or assistant context.
- Switching modes retains inactive media in the draft; restoring a photo draft retains the mode, audio prompt and required-photo labels.
- Existing video-reference and carousel modes retain their previous contracts.
- Shared queue, GPU admission and mining ownership are unchanged.

## Verification

- Frozen Linux candidate: gateway, promptassistant, inference, mining, store, config and gateway command tests passed with an isolated PostgreSQL fixture.
- 467 JavaScript tests passed.
- 12 browser tests passed at 390/768/1440/1920 px, with an additional 320 px bounds check and screenshot.
- New photo native/LTX branches, including optional enhancements, validated against fresh live ComfyUI object_info; invalid photo inputs have regression tests.
- Original workflow SHA-256 remains `920d380163e88e82381d7b4c87ccea696014628de8d4904fd12f8cbf38d2b4dd`.
- Release first refused the unexpected external Ollama process. Read-only inspection proved it to be an idle loopback server with zero loaded models. Subsequent deployment checks pinned its exact process identities, creation times, command lines and listener, and rejected any added runner or loaded model. It was not stopped or reconfigured.
- Historical, already-drained uncertain receipts retain the exact narrow exclusions documented by the prior incident; no receipts or user jobs were modified.

## Open Acceptance Gates

- Authenticated photo+LTX production smoke passed after the user explicitly authorized resetting the existing `workflow-test` password in the database. A cryptographically random password was hashed with the application's HashPassword function, stored using Windows DPAPI in an ACL-restricted local file, and verified through one normal HTTPS login. Only this user's old sessions were revoked; roles and permissions were unchanged. No session was fabricated.
- Test job `622ed1350c0aa385232f764b`, ComfyUI prompt `2777b4ce-6e3f-4d60-bc3d-33ed3695b47a`, completed through the normal Gateway preflight, resource queue and GPU guard. Input was the neutral bundled ComfyUI example drawing; photo mode, 480 quality with half-resolution base, five seconds, LTX sound, optional branches off.
- Output: `C:/Work/ComfyUI/output/AIHub/Video-622ed1350c0aa385232f764b_00001-audio.mp4`, 181,185 bytes, H.264 256x256, 124 frames, 5.1667 seconds; AAC 48 kHz, 5.162 seconds. All frames and audio decoded. Audio RMS 0.012155, peak 0.103012; frame content is nonblank and changes over time. The inspected middle frame preserves the simple clothed drawing subject.
- Mining stopped under the normal scheduler and automatically returned after completion (new miner PID 139408, started 18:59:29 Europe/Moscow). Post-test GPU usage was 100%, approximately 489 W; held/waiting/uncertain GPU work and mining leases both zero.
- Subsequent full-cycle production tests generated two 1216x1616 adult portraits, animated them with H3 native audio and LTX/T8 audio, verified fresh-browser retrieval and playback, and confirmed running-task cancellation plus automatic mining recovery. See [full-cycle evidence](AIHUB_FULL_CYCLE_2026-09-20.md). Optional-branch VRAM use and deliberate failure recovery remain separate acceptance gates.
- DLSS remains disabled. Blueforcer's installer uses a stale `3.0` tag; the actual v3.0 archive is at https://github.com/Merserk/dlss5-visual-enhancer/releases/download/v3.0/DLSS.5.Visual.Enhancer.v3.0.zip (466,919,995 bytes).
- The archive was downloaded and five runtime binaries extracted only for signature inspection. Nothing was installed or executed and no antivirus exclusions were added.
- `nvngx_dlss.dll`: valid NVIDIA signature. `nvngx_dlssnr.dll` (165,830,144 bytes), worker `nvngx.dll`, `dxgi.dll` and `renodx-dlss5.addon64`: unsigned.
- NR SHA-256: `6EB209E764F39872625DEBD6ABAF45E2BB6322F6F270F781F70C059AE30B3927`; worker SHA-256: `AE871BF387B84E59154DD666BBB6C0E03F466FAA2BA99687D7144C13E69F3DDF`.
- User decision requested before installing this third-party runtime. Its worker protocol differs from the installed RH implementation and must be tested, not substituted blindly.

## Recovery

Keep the previous `ai-gateway-ready:20260920-aihub1` image and protected backup. Do not restore the database over newer user data. Any binary rollback requires confirmed queue drain; the old build does not support new photo-mode jobs, so preserve their data and do not retry them on the old builder.
