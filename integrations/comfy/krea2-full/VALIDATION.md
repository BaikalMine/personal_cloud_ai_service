# Production Validation, 2026-10-13

Final Gateway image: `ai-gateway-ready:20261013-krea-pro-r7`, healthy.
ComfyUI 0.37.0 is online. CPU-only staging process 14596 on port 18188 was
identity-checked and stopped. Harness and native agents were not redeployed.

## Real Gateway Runs

All runs used our neutral adult/ceramics test scene and Gateway admission, not
direct ComfyUI submission. Only the final output was archived.

| Operation | Public job ID | Final pixels | Result |
| --- | --- | --- | --- |
| Four references, SAM3, skin tone, VOSR2 2x | `a96362ab34c6c69c492a0c23` | 1280 x 1664 | completed |
| Identity Edit, two references | `3be61d5af4d62605ddb71220` | 640 x 832 | completed |
| Identity Edit, one reference, background removal | `44a6d805ad184f4652a574ab` | 640 x 832 | completed |
| Depth ControlNet, lighting, skin texture/restoration | `be65d59f9a36688f2014a4c6` | 640 x 832 | completed |
| AnyPaint with uploaded white-on-black mask | `3c13c668bdf90a6162e40619` | 640 x 832 | completed |
| AnyPaint percentage outpaint (r3) | `36d6ee6552e14f1eab35fe4a` | 768 x 832 | completed |
| Text, 1792 x 2384 base, VOSR2 2x | `397c054d0349eb5a3a645026` | 3584 x 4768 | completed |
| Text with positive/negative Moodboard settings (r7) | `259d3b9e5c44e3a0d53201fd` | 640 x 832 | completed |
| Cancel during a large-resolution generation | `d35719717eff785d9e232f0a` | no final image | cancelled |

Earlier r1-r5 reference/identity/control runs were not sufficient evidence of
active operation-specific branches: saved author bypass panels disabled their
encoders. This was fixed before the r6 runs above. Graph tests now require the
actual reference encoder, identity patch/adapter and ControlNet nodes in the
reachable final graph, including the fourth reference connection.

Four identical reference photos in the test can bias the model into repeated
composition. That example verifies execution and dimensions, not the quality of
four genuinely different semantic references. Individual artistic results remain
dependent on model, references and prompt.

## Automated Checks

- All 332 source UI nodes retained; 17 exported source variants CPU-validated.
- 91-class live schema fixture; all optional effect branches validate final 4071.
- 50 blocks / 341 typed controls, with strict scalar/range/enum allowlists.
- Gateway, store and mining regression suites passed (`go-regression-r7.log`).
- 68 output-geometry/assistant-state JavaScript checks passed (`js-regression-r7.log`).
- Five source-audit tests passed.
- Desktop 1280 x 900 and mobile 390 x 844 UI/preflight checks passed, no browser
  errors; dialog close button stayed inside the viewport.
- Jobs/drafts/recipes preserve full settings; style LoRAs remain optional.
- Speed Boost unchecked uses growth step zero, not LC's manual growth default.
- Cancellation released GPU work, executor permits and mining leases to zero.
- Mining inventory confirmed onezerominer running again after test completion.

Reports, recover receipts and PNG results are in
`artifacts/production-release-20261013-krea-pro-r1`, including later release runs.
Build/deployment manifests are in the corresponding r1-r7 release directories.
Not every combination of 341 controls, every catalog model or every LoRA was
GPU-tested. Auxiliary model files were verified by manifest size and SHA-256.
