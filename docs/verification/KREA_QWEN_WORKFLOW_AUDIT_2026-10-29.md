# Krea2 And Qwen Workflow Audit, 2026-10-29

## Changes Deployed

- Gateway `20261029-qwen-cfg-note-r1` clarifies that Qwen CFG 1 disables negative conditioning and that CFG above 1 costs additional resources. Existing default CFG and model behavior are unchanged.
- Gateway `20261029-krea-one-x-r1` fixes Full Krea2's 1x selection: it bypasses VOSR2 instead of sending the unsupported `1x` value into VOSR2. The bypass takes precedence over the advanced 4046 toggle; 2x/3x and all other settings retain their prior behavior. The selection and its fidelity tradeoff are now labeled explicitly.
- The administrator's mounted `WORKFLOW.md` was updated atomically after verifying it matched the published baseline, with the original preserved beside it. It now documents the current combined prepare call, optional plan, automatic image presentation and three-day output retention.

## Verification

- Qwen CFG/negative prompt UI tests passed on 390 px mobile and 1440 px desktop; Full Krea2 1x selector tests passed at both sizes.
- Gateway tests validate 1x graph bypass across text, references, identity, control, inpaint and outpaint, including a conflicting explicit advanced toggle, against a fixture node schema. Existing optional branch tests also passed.
- Forty isolated Harness Ultra Python tests passed without GPU, including unchanged seed, base sampling and model inputs between synthetic 1x and 2x tests.
- Independent current website and Harness builders produced equivalent synthetic graphs for seven scenarios: text 1x and 2x, references, identity, control, inpaint and outpaint. Only destination-related SaveImage fields were excluded. This checks graph structure and values, not generated pixels. Fixtures and comparison code are `artifacts/krea-mode-parity-fixture.json` and `integrations/harness-ultra/check_modes_parity.py`.
- Gateway readiness was checked after deployment. Protected Harness, ComfyUI, mining and native process identities were preserved.

## Remaining Work

With the user's permission, two production Harness image jobs were run using the same synthetic adult portrait prompt, CyberRealistic Krea2 v40 model, seed 4172061, 768x1024 base canvas, 10 steps, split 6, CFG 2/1, detail 0.34, Euler/simple, no LoRAs and no optional processing. Both exact graphs passed live validation before submission. Only the VOSR2 scale changed:

| Variant | Harness job | Actual image | Recorded job elapsed | Client wall time |
| --- | --- | --- | --- | --- |
| Native 1x | `993c7eb5-402c-4686-8d99-ea3f793c6c93` | 768x1024 | 14.8 s | 20.0 s |
| VOSR2 2x | `19a532f4-8078-4188-89a0-69c42d3b8a95` | 1536x2048 | 32.7 s | 41.9 s |

These timings include admission, model preparation and settlement; the client measurements also include polling and are not pure GPU sampling times. They are single measurements, not a performance benchmark or a peak-VRAM measurement. On visual inspection, the 2x version appeared softer and more smoothed in skin and facial texture, despite its larger pixel dimensions. The underlying generations were separate runs, so even the same seed does not prove that every difference is attributable exclusively to VOSR2. This is one comparison, not a universal quality conclusion.

The service paused and resumed the running SRBMiner-MULTI automatically. Afterwards it was running at 100% GPU utilization; the active GPU work and mining lease counts both returned to zero. Temporary inspection copies were removed. The two synthetic results remain in Harness Ultra history under its existing three-day retention policy.

Harness currently offers Krea2 and MOSS only in the administrator environment. Normal-user Harness has no image tools; Qwen, Flux and MiniMax tools are not implemented there. Bridging those requires per-user authorization, isolated history and file ownership, GPU lifecycle, cancellation and schema/parameter parity tests. Do not forward the administrator's unrestricted image-service key or history to ordinary users. That integration was not implemented in this release.
