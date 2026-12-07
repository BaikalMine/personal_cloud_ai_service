# AIHUB editing integration

## Scope

Implementation based on the 283-node review in
`artifacts/aihub-review-20260922/review.md`. The original ComfyUI workflow is
unchanged. A subsequent production release and real GPU checks are documented
in `AIHUB_GPU_RUNS_2026-09-22.md`; visual-quality limitations remain explicit.

- Manifest v10 adds `aihub_task` and opt-in `aihub_audio_reference`.
- Video tasks distinguish reference generation, character replacement and
  clothing replacement. Replacement requires a photograph with the appropriate
  declared role. The task contract and compacted picture-role order reach H3
  even when the assistant is bypassed; the user's stored text is not overwritten.
- Original sound connects to `ref_video_audios.ref_video_audio_0`; LTX sound
  connects to `ref_audios.ref_audio_0`. Neither connects unless explicitly enabled.
- T8 remains independent. Seed-VC voice samples remain outside H3 references.
- Assistant context, invalidation and request serialization include the task,
  audio-reference flag and T8. Instructions distinguish conditioning from audio
  latent locking and never claim to have listened to or transcribed the track.
- SAM3 uses expand=18 / blur=4; Sapiens uses expand=28 / blur=8.
- Existing manifest-based draft and replay storage carries both new fields.

## Verification

- Native Go Gateway and prompt-assistant suites passed.
- Isolated Linux/PostgreSQL suites passed: Gateway (121.5s), prompt assistant
  (2.8s), store (44.8s), thumbnail (5.2s). Test database container was removed.
- Graph branch tests include original/LTX audio conditioning against the saved
  installed ComfyUI schema. Independent tests cover all reference/T8 combinations.
- 20 Chromium UI tests passed on 390x844 and 1440x900, including mode changes,
  assistant serialization, duration matching, DLSS, upload and ordinary MiniMax.
- Screenshots: `artifacts/aihub-editing-ui-final/test-results`.
- Local fixture preview: `http://127.0.0.1:18123/preview/generate`.

## Subsequent Verification

The GPU runs and frozen production release below were subsequently completed;
see `AIHUB_GPU_RUNS_2026-09-22.md` for results and remaining quality findings.

- Perform an actual GPU render for paired original audio and LTX reference audio,
  inspect action/identity/wardrobe and timing, and verify cancellation/lease release.
- Build a frozen release from the previous production source with an explicit
  file allowlist. `studio.css` also contains a pre-existing unrelated grid change;
  do not inadvertently deploy it with the new field-spacing rule.
- No exact-background or perfect lip-sync guarantee: H3 generates new frames;
  no final masked composite exists. Strict region editing requires a separate
  pipeline.
- The streaming post-processing order remains FG -> NR -> RTX. Changing it to
  the author's RTX -> FG -> NR needs same-source quality and memory comparisons;
  this patch does not silently change the validated streaming implementation.
