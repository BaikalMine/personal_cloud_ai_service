# User Profile Acceptance - 2026-09-09

## Scope

F10/D08 administrative user detail, implemented in the actual Gateway routes
and embedded assets. This is local acceptance, not a production deployment.
The profile now has native access, tasks, activity and sessions routes. It
preserves password, account-state, mining and generation-policy operations.

The screen is an operator's object detail: identify the user, inspect effective
access, edit specific rights, verify the result, or investigate their tasks and
sessions. It keeps the existing neutral/mint design system, shared form controls
and unframed sections. Mobile puts the settings summary directly before save.

## Implemented Contracts

- `admin_user_profile.go` owns route parsing, tab data and safe administrative
  view models. Only the access tab loads the model catalog. Tasks are scoped to
  the selected owner, with no owner-only thumbnails or editor URLs. Generation
  tasks link to the existing administrative job inspector.
- `store/user_profile.go` provides 50-row activity/session pages, literal search,
  stable time/ID ordering, last-page clamping and one repeatable-read snapshot
  for the count, clock and rows. Expired/idle sessions are excluded. Token hashes
  never enter the rendered session view model.
- Access editing shares the invitation parser, quota fields and summary model.
  Photo/video daily and total values remain separate. Unlimited is explicit;
  training-only priority does not grant generation or mining pause. Effective
  access incorporates disabled/expired state; displayed quota use comes from
  the existing quota query, including its Moscow calendar-day boundary.
- Invalid access submissions retain entered values. Native server review does
  not persist; native save works without JavaScript. JS adds conditional fields,
  immediate summary updates and a dirty-navigation warning.
- Missing saved workflow, model and LoRA selections remain checked options, so
  temporary catalog loss cannot silently widen an allowlist during save.
- POST operations require CSRF and a real target. Admin rights cannot be edited,
  disabled or deleted through this profile. A single-session revoke verifies
  ownership, excludes the current actor session, closes only its WebSockets and
  records an audit event. Session filters/pages survive the action redirect.
- Activity is paginated as real requests, not silently merged/truncated to 20
  items. Request query strings are removed before rendering.

## Verification

All commands used read-only source mounts for Go and a dedicated, unpublished
PostgreSQL container backed only by tmpfs. No production DSN was used.

| Check | Result |
| --- | --- |
| `go test -p 1 -count=1 ./...` with PostgreSQL | All packages passed |
| Targeted Store/Gateway `-race` for profile, access and invitations | Passed |
| `go vet -p 1 ./...` | Passed |
| Complete JavaScript unit/contract suite | 197 passed |
| Profile Chromium, 390/768/1440/1920 | 49 passed, 3 intentional narrow-only skips |
| Profile Firefox, 390/1440 | 25 passed, 1 intentional skip |
| Profile WebKit, 390/1440, final | 25 passed, 1 intentional skip |
| Invitations, access lists and shell regression, four widths | 85 passed, 15 intentional skips |
| Reviewed user-detail baselines, no-update rerun | 4 passed |
| Final Chromium and Firefox single-session navigation checks | 2 passed each |

Profile tests cover both themes, axe WCAG checks, native history, save/reload,
invalid input repair, training-only access, 125-row pagination, literal search,
owner/account states, missing model policy, unavailable scripts, a genuine
JavaScript-disabled keyboard flow and 320px controls. Full-page images for
access, tasks, activity and sessions were inspected, including tablet and wide
layouts. Policy and narrow session detail screenshots are retained as evidence.

Two initial JS contract expectations still assumed inline profile fields and
old video-limit wording. They now verify the composed partials and shared quota
owner, and check the same base-versus-upscale meaning on both access forms.
The first WebKit run had two test navigation races after asynchronous custom
confirmation. Waiting for the successful revoke URL before settling the page
resolved both; the final full WebKit run passed. No product workaround was added.

Artifacts: `artifacts/profile-acceptance-chromium`,
`profile-acceptance-firefox`, `profile-final-webkit`,
`profile-access-regression`, `profile-baseline-verified` and
`profile-session-final-chromium`. Only the four `user-detail.png` baselines
were updated in this acceptance step. Unrelated baseline drift was not accepted.

## Conditional Training Limits

The current private-workbench policy already enforces one active training job
per user through `lora_training_jobs_user_active_idx`, including queued work.
Dataset persistence enforces 20 live datasets, 100 images and 512 MiB per
dataset, 100 snapshots, and 2 GiB of stored source assets per user. Asset quota
checks serialize on the owner row. Existing full PostgreSQL tests cover these
paths, including rejection of a second active training job.

These are fixed operational limits, not editable account or invitation quotas.
This stage does not add lifetime/daily training-count billing or per-user
overrides. That conditional F10 extension remains a product-policy decision;
no UI field claims that it exists. It must use transactional admission/storage
enforcement if introduced, not only a display or client-side validation.

## Boundaries

The dedicated profile PostgreSQL container and network were verified and
removed after the tests. The isolated preview remains on
`http://127.0.0.1:18100/preview/user` with synthetic data.
Production, ComfyUI, agents, GPU work and mining were not changed or restarted.

The core profile/admin scenarios are verified locally. Full project-wide D10
acceptance, field-level error/recovery consistency across every route, real
GPU/quality tests and controlled rollout remain separate work. F11-F15 and
other previously documented roadmap residuals are not closed by this report.
