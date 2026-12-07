# AIHUB Production Full-Cycle Test

Date: 2026-09-20, Europe/Moscow. Production: `v2026.09.20-aihub.2`.
Evidence directory: `artifacts/full-workflow-test-20260920/`.

## Scope and Access

All five submissions used the normal public HTTPS UI, preflight, authenticated
`workflow-test` account, Gateway queue and GPU guard. No direct ComfyUI submission,
manual mining stop, invented session or lock deletion was used. Existing account
password reset was explicitly authorized; credentials remain DPAPI-protected.
No application code, deployment or service restart was needed during this test.

## Completed Outputs

| Case | Gateway job | Elapsed | Output |
| --- | --- | --- | --- |
| Portrait 1 | `9136c5118c7bb1315855a7d8` | 30 s | PNG, 1216x1616 |
| Portrait 2 | `d034b604ea004bb2843786e4` | 28 s | PNG, 1216x1616 |
| Photo 1 + H3 native audio | `6dc9ae60d20ca2492510eb5c` | 50 s | H.264, 512x704, 1,329,050 bytes |
| Photo 2 + LTX audio + T8 | `fd5d2137789880c157ebcdd6` | 119 s | H.264, 800x1056, 1,492,236 bytes |

Portrait prompts specify fully clothed adult women aged 26 and 28. Both use
PhotoFlow Krea2 with BSSDesirexKrea2_x2INT8ConvrotFastest. Actual source photos
were selected from the Gateway gallery, not injected into ComfyUI directly.

Both video outputs contain 124 frames and last 5.1667 seconds. H3 native audio
is AAC 32 kHz; LTX audio is AAC 48 kHz. Quality profiles were 720 and 1080,
respectively, with half-resolution base disabled. The profile limits the long
edge, followed by model alignment, so it does not promise 720/1080 pixels wide.
The video engine is H3; LTX supplies audio in the second case, not video frames.
T8 was enabled for the second case; Gemma enhancement, Seed-VC, rembg, RTX and
DLSS were off. Full prompts and options are preserved in submission journals.

## Media and Browser Checks

- All video frames and audio samples decode with PyAV; neither video is blank
  or frozen. Selected visual frames preserve recognizable subject, outfit and
  setting. Native H3 shows the requested small wave. The LTX/T8 subject speaks
  and changes expression; the requested hand gesture is not clearly demonstrated
  by the inspected frames.
- CPU-only Whisper base.en recognized `Hello, it is a beautiful day.` and
  `Welcome back. Let us get started.` Matching words validate speech content,
  not subjective sound quality or precise lip synchronization.
- Decoded audio RMS: 0.17246 / 0.13303. Floating-point peaks: 1.26664 / 1.21229.
  AAC reconstruction can overshoot full scale. These values warrant a separate
  listening/headroom check and are not, by themselves, proof of audible clipping.
- The submitting browser was closed after dispatch. Each job finished and was
  recoverable in a fresh authenticated browser without another submission.
- Both videos reopened at 390x844 and 1440x1000. Authenticated media playback
  advanced beyond one second, readyState=4, correct dimensions/duration, no
  media errors, no JavaScript exceptions and no horizontal page overflow.
- This is browser-close/reopen coverage, not a simulated TCP outage, browser
  suspension on a physical phone, or a backend-crash recovery test.

## Running Cancellation

Separate job `b8113370cd66d86c645b8686`, ComfyUI prompt
`11120a76-dca5-4369-b984-b0158e96ee61`, was submitted normally and allowed to
reach `running`. The test clicked the ordinary Cancel Generation button.
The cancellation endpoint returned HTTP 200 with `cancelled=true`; the job
became `cancelled` rather than `failed` or `completed`.

ComfyUI independently recorded `execution_interrupted` at node 14,
`SamplerCustomAdvanced`, at 19:32:26.500 MSK. Gateway confirmed cancellation at
19:32:28.580. The test observed running at 19:32:23.475 and terminal cancellation
at 19:32:31.974. Thus cancellation was confirmed within approximately nine
seconds of the UI action, not merely hidden in the UI.

## Resource Recovery

Mining automatically returned after both photos, both successful videos and
the cancellation. After LTX/T8, miner PID 72520 started at 19:25:20. After
cancellation, PID 270388 started at 19:32:28. Final checks found:

- Gateway nonterminal generation jobs: 0.
- GPU work in waiting/held/uncertain states: 0.
- Quick-generation mining leases: 0.
- ComfyUI running and pending queues: 0.
- GPU utilization: 100%, mining power approximately 488 W, memory 6853 MiB.
- Readiness at 19:33:25: ready=true, degraded=false; all listed services online.

## Remaining Coverage

This confirms the requested two-photo/two-video production journey, native H3
and LTX/T8 audio, retrieval after browser closure, playback and running-task
cancellation. It is not an exhaustive qualification of the workflow matrix.
Multi-photo inputs, long durations, deliberate backend/network failures,
Gemma audio enhancement, Seed-VC, rembg, RTX and DLSS need dedicated real-GPU
acceptance runs. No controlled peak-VRAM measurements were collected. DLSS
remains disabled pending the separate unsigned-runtime installation decision.
