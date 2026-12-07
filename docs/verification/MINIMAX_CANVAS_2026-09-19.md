# MiniMax Video Canvas Regression

Installed: 19 September 2026, 20:42 MSK, Gateway `v2026.09.19-video.1`.
Image: `sha256:b9e7577aafe63300167ce84b9a145e416195a47d9c7f97d7e145126434310313`.

## Evidence

Both recent video failures, ComfyUI prompts
`a3de1a93-ec16-4a3c-aa55-d6a79b183aa8` and
`02c20733-4468-4614-91c3-025c6b1f5344`, supplied width 1216 and height 1616
to MiniMaxH3ImageToVideo. SamplerCustomAdvanced failed in the installed
MiniMax `patchify_video` with invalid reshape `[1,24,1,1,50,2,38,2]` for
184224 elements. This is not an OOM or retained mining lock.

The shared form carries photo aspect/megapixel settings across workflow changes.
`prepareGeneration` correctly resolved video dimensions from the reference and
quality, but `workflowDefinition.buildPrompt` called `normalizeAndValidate` again.
That shared normalization reapplied photo dimensions over the video canvas.
Height 1616 creates an odd 101-cell latent dimension; MiniMax's spatial patch
requires even latent dimensions (32-pixel alignment in the source canvas).

## Fix and Verification

- The photo dimension calculation no longer runs for the MiniMax builder.
- The final MiniMax graph boundary rejects nonpositive or non-32-aligned sizes.
- Regression covers both frame/reference modes, all four video quality levels,
  and retained 3:4, 16:9 and custom photo settings with a synthetic 1216x1616 image.
  The regression failed before the fix and passed afterwards.
- The installed ComfyUI patchifier was isolated with Python AST and run on CPU:
  1216x1616 reproduces the exact production error; 352x480, 512x704, 800x1056 and
  1056x1440 pass. No user media or model inference was used for this check.
- Frozen candidate: 91 focused top-level Gateway tests, 451 Node tests and the
  actual-process assistant recovery test passed. Adjacent Krea2/Flux2 graphs pass.
- Only Gateway was replaced, retaining assistant.3 changes. Schema 95 and the
  inference-worker container are unchanged; ComfyUI and model files were untouched.
- Mining PID 87500 was unchanged across deployment. Post-check showed 96% GPU,
  about 488 W, zero active Gateway GPU reservations and zero mining leases.

The current ComfyUI history contains only the two failed MiniMax runs, so a past
successful run was not available for direct comparison. A complete production
video render has not been run after this deployment. The fix applies server-side
to new submissions without requiring a page refresh; it does not rewrite history.

Artifacts: `artifacts/production-release-20260919-video1/`. Rollback is Gateway
image `ai-gateway-ready:20260919-assistant3` after draining active work, with no
database restore or executor restart.
