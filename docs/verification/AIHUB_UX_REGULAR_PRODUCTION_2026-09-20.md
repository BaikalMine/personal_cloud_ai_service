# AIHUB UX and Regular Model Release: 2026-09-20

## Production

- Version: `v2026.09.20-aihub.3`.
- Image: `ai-gateway-ready:20260920-aihub3-r2`.
- Image digest: `sha256:2cd1435ba506129d10b972e23160ce1b5fd1c7d7b2b3377ee073dcba08fde665`.
- Deployed at 20:44 MSK. Database schema remains 95.
- Backup restoration was verified in an isolated PostgreSQL container.
- ComfyUI, the owned inference executor, external Ollama and PostgreSQL were not restarted.
- Miner PID 145668 was unchanged across the deployment itself.
- Source is frozen in `artifacts/production-release-20260920-aihub3-r2/source`; only 28 explicitly listed files were overlaid on the previous production source. Other worktree changes were not released.

## Delivered

- Model choice includes installed 10Eros beta5 Turbo and ordinary MiniMax H3 Ref2VA INT8 ConvRot.
- Turbo uses 6-8 steps and its existing sampler; regular Ref2VA uses 20-25 steps, Euler/simple, video/audio shifts 11/3, without a Turbo adapter.
- Model and mode selection precede source materials, the main scene/action prompt, and separate LTX sound settings.
- Advanced AIHUB controls are collapsed by default. Empty photo slots are progressively disclosed.
- Assistant context includes every active photo (up to nine, five for carousel), its role, mode, audio source/specification, and optional Seed-VC purpose.
- Fixed shared metadata numbering that previously clamped photos 5-9 to number 4.
- Video input is authorized against the current user's upload namespace, sampled into four bounded CPU-decoded frames, then sent after the numbered photo inputs.
- Workflow-specific instructions distinguish identity, wardrobe, style, background, motion and timing, H3 prompt sections, LTX audio and post-generation Seed-VC.
- Changing relevant source/audio context invalidates old assistant proposals.
- AIHUB models now have their own administrative compatibility scenarios instead of being tested as the older MiniMax workflow.

## Automated Verification

- All 470 JavaScript unit tests passed.
- Frozen Linux candidate passed full Gateway, promptassistant, thumbnail, inference, mining, store, config and gateway command tests with an isolated database.
- Actual Linux FFmpeg storyboard decoding passed, including out-of-range rejection.
- 66 applicable UI cases passed across 390, 768, 1440 and 1920 widths (65 in the final suite, then the navigation case passed after its URL assertion was corrected to allow existing query parameters).
- Six redundant navigation viewport cases were intentionally skipped; browser-engine navigation uses the canonical desktop viewport.
- Firefox and WebKit executables were unavailable, so these engines were not verified.
- Five existing workflow launch/draft contracts were compared directly against the preceding preview. Active fields were unchanged; inactive `aihub_mode` is now excluded from non-AIHUB launches.
- Older wire golden files also contain a pre-existing `video_audio_start` mismatch, reproduced against the previous preview. They were not silently regenerated.
- Initial preview failures were traced to obsolete preview-only draft/assistant fixtures. Final checks used production candidate assets and updated test fixtures, without changing frozen production source.

## Real Production Tests

### Assistant and Cached Recovery

- Authorized account: `workflow-test`; credentials were neither printed nor reset.
- Job: `7345a48a-db85-491c-94ac-b017f579b029`.
- Two fully clothed adult portrait references with distinct scene/style roles, plus a real video reference.
- Model: `huihui_ai/Qwen3.8-abliterated:27b-q8_0`.
- Browser page closed after the accepted submission; job completed independently.
- Response explicitly covered Picture 1, Picture 2 and Video 1 as inspected sources.
- A subsequent authenticated GET returned the identical cached prompt, with no second inference.
- Model-reported duration: about 69 seconds.
- The generated prompt is an editable proposal, not a guarantee that the model follows every stylistic instruction.

### Ordinary Ref2VA Generation

- Job: `0483179b588708fce8d91613`.
- Model: `MiniMax/MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors`.
- Preflight validated the 16-node graph; 25-step generation completed in 94 seconds.
- Media 359: H.264, 512x704, 124 decoded frames, 5.167 seconds; AAC audio at 32 kHz.
- Frame inspection and pixel differences confirmed nonblank, moving content.
- CPU Whisper recognized: "Hello, it is a beautiful day."
- Authenticated playback passed at 390x844 and 1440x1000 with no JavaScript errors or horizontal overflow.
- Evidence and local video: `artifacts/aihub3-live/`.

## Final Resource State

- No nonterminal generation or assistant jobs.
- No waiting/held/uncertain GPU work.
- No mining pause leases.
- Mining resumed automatically: PID 295276, started 20:50:13 MSK; GPU 100%, approximately 489 W.
- DLSS remains disabled. No untrusted DLL was installed.
- Assistant video understanding uses four frames, not a full temporal/audio analysis. Voice samples are acknowledged as Seed-VC inputs; the assistant does not listen to or transcribe them.
