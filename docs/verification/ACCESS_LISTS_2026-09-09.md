# Access Lists: Local Verification

Scope: F10/D08 user and invitation lists in the actual Gateway. This follows
the invitation composer and saved-template work. Production, ComfyUI, agents,
GPU jobs and mining were not changed or restarted.

## Implemented Contract

- Server-side search, account type, state, access, expiry-within-seven-days,
  sorting, counts and 50-row pages replace the unpaginated user list and the
  old first-200-invitations limit. URLs preserve filters across reloads,
  pagination and invitation actions. Changing filters resets the offset.
- Counts, clamped offsets, row selection and the status clock share one
  read-only repeatable-read transaction. Sorts have stable ID tie-breakers.
  An offset beyond the last result returns the final valid page; an empty
  match has zero rows and an explicit reset action.
- Search uses bound parameters and literal substring matching, not SQL LIKE
  wildcards. IDs remain int64 on the server and decimal strings in the UI.
  Invalid, duplicated and unsupported filter values are rejected.
- User rows show effective capabilities, account state/lifetime, independent
  photo/video quota remainders, video base-quality cap and last login. Disabled
  and expired users do not display an apparently unlimited generation grant.
  A login lock remains distinct from disabling all existing access.
- Invitation rows describe the settings the link grants, not a live user's
  remaining quota. Link expiry, use count and the resulting account lifetime
  are separate. Removed creators are explicit; no invitation token is exposed
  by the list. Removing revocation does not extend expiry or reset uses.
- Effective-access details reuse the existing access-summary component.
  Editing remains in the user detail page, outside list rows. Narrow layouts
  wrap into labelled rows rather than a horizontally clipped desktop table.
- GET filters and pagination work without JavaScript. Icon-only pagination
  and deletion controls have native textual fallbacks. Existing administrator,
  CSRF and confirmation checks remain. List responses use `no-store`.
- A list-read failure after invitation creation preserves the already issued
  link and offers a list refresh instead of losing the successful mutation.
- After conditional invitation fields are initialized, `#access-results` is
  aligned again once. This fixes a Firefox 320px case where the earlier native
  anchor position no longer matched the form's final height.

## Verification

- Full `go test -p 1 -count=1 ./...` with isolated PostgreSQL passed. Relevant
  package times: database 27.106s, Gateway 91.780s, Store 27.402s. The initial
  run without `-p 1` failed because packages concurrently reset the same test
  schema. The sequential rerun passed; no production database was involved.
- PostgreSQL tests cover 125 users, 225 invitations, no duplicate/missing rows,
  clamping, literal wildcard characters, every supported sort, deleted
  creators, status precedence, effective admin/disabled/expired access and
  Moscow-day quota usage. HTTP tests cover administrator checks, CSRF,
  invalid filters, redirects after mutation and preservation of an issued
  link when a subsequent list read fails.
- Targeted `go test -race -p 1 -count=1` for access lists, invitations,
  templates and queue priority passed: Store 2.651s, Gateway 2.731s.
- Offline `go vet ./...` passed. The changed Go files were formatted with
  gofmt. `git diff --check` passed with only existing line-ending notices.
- Final JavaScript unit checks: 196 passed, no failures.
- Final Chromium list suite: 34 passed, six intentional skips (52.0s), across
  390/768/1440/1920 and separate 320px cases. Firefox: 18 passed, two skips
  (40.6s). WebKit: 18 passed, two skips (38.9s), desktop and mobile. The
  repaired Firefox anchor cases also passed three repeats, nine checks total.
- Both themes, long names, exact IDs above Number.MAX_SAFE_INTEGER, pages
  beyond 200 invitations, filters/reload/reset, no-JavaScript navigation,
  cancel-before-delete and narrow controls were exercised. User-list axe
  checks found no serious or critical violations.
- Eight full-page baselines were visually inspected and updated only for
  `users.png` and `invitations.png` at the four canonical widths. The unchanged
  user-detail baseline passed. Their repeat gate passed 12/12 without updates.
- Shell and invitation regressions passed 27 checks, with three intended
  skips, before the final anchor-only JS correction. Final post-correction
  form/template/no-JavaScript and screenshot regression passed 24/24 without
  updating baselines (50.9s).

Visual capture initially mixed two long pages in one test and produced
misframed invitation captures after a full-page user screenshot. The pages
now have independent visual tests; long list captures use the repository's
existing component-chrome exclusion stylesheet. Native anchor visibility is
asserted separately before capture. The additional Firefox anchor failure
was fixed in product initialization, not suppressed in the test.

Final artifacts:

- `artifacts/access-lists-anchor-final-chromium`
- `artifacts/access-lists-anchor-final-firefox`
- `artifacts/access-lists-anchor-final-webkit`
- `artifacts/access-lists-anchor-fixed-firefox`
- `artifacts/access-lists-final-regression`
- `artifacts/access-lists-baseline-verified`
- `artifacts/access-lists-regressions`

The temporary tmpfs PostgreSQL container `gateway-f10-lists-db-20260909` and
its otherwise empty network `gateway-f10-lists-tests-20260909` were removed
after database checks. Local preview remains available on the ordinary bridge
at http://127.0.0.1:18099/preview/users and /admin/invites, bound only to loopback.

## Remaining Work

F10/D08 are not complete. User-profile tabs and the same effective-access
summary beside editable user settings remain. Conditional per-user training
caps need a product decision and real enforcement if required. Full product
acceptance, the previously recorded unrelated generation/profile screenshot
drift, real GPU acceptance and controlled deployment remain open. No claim of
a green full-product screenshot gate or production rollout is made here.
