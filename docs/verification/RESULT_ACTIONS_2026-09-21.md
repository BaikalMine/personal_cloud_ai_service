# Generation Result Actions, 2026-09-21

## Scope

Polish the existing generation result workbench, specifically the mobile waiting
state shown by the user. The user needs status, task details, recovery and cancel
without a tall, right-aligned stack of buttons. Keep the existing Go templates,
shared tokens, Lucide icons and submission controller; no new dependencies.

- Task details first, icon-only status refresh, cancellation aligned separately.
- 44px touch targets; compact labels retain full accessible names and tooltips.
- Failed/finished retry remains a visible text action. Pending cancellation is
  disabled and labelled, without changing the cancellation protocol.
- Empty active result surfaces size to content, removing the unused tall area.
  Media and visible history inspectors are not collapsed.
- The original result-controls candidate changes only `_generation_sections.html`,
  `generate.js` and `style.css`. The final combined release also includes original
  prompt restoration, documented in `ASSISTANT_ORIGINAL_2026-09-21.md`.
  Unrelated catalog, reference-analysis and studio-editor changes are excluded.

## Verification

- 80 Playwright tests passed in 4.3 minutes at 390/768/1440/1920px, including
  explicit 320px checks and dark/light themes.
- Covered queue, pending cancellation, failure retry, authentication loss,
  unknown/lost responses, page restore, batch cancellation, cross-tab state,
  accessible names, target size, overlap/overflow and serious/critical axe checks.
- Inspected screenshots at 320px, 390px and desktop/light. An initial 320px wrap
  was fixed by reducing horizontal padding, without shrinking touch targets.
- Final frozen-source Go tests passed: gateway 133.486s, store 50.426s,
  moderation, thumbnails and config. No new generation or GPU probe was needed.

## Release Status

Candidate: `artifacts/production-release-20260921-resultui2`.
Version: `v2026.09.21-resultui.2`.
Image: `sha256:376a0e2c02f8f2db67ccb51b37dfde67726d01ed1c7b4a821a95afcdc5dcfca0`.
Base/rollback: `ai-gateway-ready:20260921-dlss2`.

This initial candidate was not deployed. The production check around 15:08 MSK found two unfinished jobs,
with one running in ComfyUI and GPU utilization at 100%. No service was stopped,
no job was cancelled, and no production data was changed for this UI work.

`deploy.ps1` preserves the previous release's idle admission checks, verified
database backup/restore, process identity checks and rollback. Run it only after
all admitted jobs finish. `verify-production.cjs` is prepared for authenticated
read-only postflight: actual production assets plus a synthetic pending state,
with every non-read browser request blocked and zero GPU submissions.

## Final Combined Release

Superseded by `artifacts/production-release-20260921-resultui4`, version
`v2026.09.21-resultui.4`, deployed at 15:34 MSK after the queue became idle.
Final frozen source passed 88 browser cases including the restoration feature;
the original 80-case submission regression run remains applicable to unchanged
submission logic. Final Go tests passed (gateway 140.119s, store 45.280s).

Production authenticated read-only checks passed at 390px and 1440px with synthetic
queue/assistant fixtures and exact static asset hashes. Visual checks confirmed
the compact single-row controls at 320px and the mobile restore button. No GPU
jobs were submitted by tests. The temporary local preview is stopped.
See `ASSISTANT_ORIGINAL_2026-09-21.md` for deployment and service postflight details.
