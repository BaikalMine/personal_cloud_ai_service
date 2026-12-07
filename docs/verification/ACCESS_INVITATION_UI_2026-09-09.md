# F10/D08: Invitation Composer

Status: implemented and verified locally with the explicit screenshot residual
below. Targeted regression, race and static checks passed.
This increment does not complete F10/D08. No production migration, account
creation, agent change, ComfyUI change or GPU execution was performed.

## Contract

The invitation composer uses the same normalized access settings as the saved
template API and manual user editing. It offers built-in starting settings,
explicit application of a saved template, save-as-new, revision-checked update,
search, count, pagination and confirmed deletion. Template IDs and revisions
remain decimal strings, including values beyond JavaScript's safe integer range.
Applying a template copies settings; later template changes cannot alter issued
invitations or registered accounts.

The form separates capabilities, photo/video daily and total limits, priority,
mining policy, link lifetime, account lifetime and activation count. Unlimited
requires an explicit checkbox; unchecked zero/blank limits are invalid. Turning
off a media family hides valid inactive fields without discarding their values.
Invalid inactive values remain reachable for correction. Training-only access
can retain queue priority independently of generation and mining preferences.

Version-2 forms first submit for a server-checked review. Creation requires the
same canonical settings digest and an explicit create action. An intervening
edit returns a new review, including without JavaScript. The digest is a review
consistency check, not a credential, authorization token or idempotency receipt.
Existing administrator authorization and CSRF remain required. Legacy forms
without the version marker retain their previous one-step behavior.

Validation errors preserve the posted values. Failed/lost template mutations do
not clear the editor or automatically retry a write; revision conflicts remain
visible. Closing or replacing template lookup rejects late responses. The saved
template dialog supports keyboard focus, Escape, readable long names and bounded
scrolling. The summary sits beside the form on desktop and after settings on
mobile. The old invitation handler in app.js was removed so the form has one
JavaScript owner.

Production registers the new CSS/JS and includes them in asset versioning. The
isolated preview uses the same Go parser and templates with an ephemeral template
store. Its final create action is disabled; the pre-existing /preview/invites
success banner is a fixture, not evidence of creating a real invitation.

## Verification

- Full Go/PostgreSQL run passed: database 22.926s, Gateway 93.121s, Store 26.666s,
  all other packages passed. No Go changes followed this run.
- Real PostgreSQL/HTTP tests cover review before creation, changed settings,
  missing digest, exact separate quotas and lifetimes, preserved invalid fields,
  existing permissions and saved-template contracts.
- JavaScript unit suite: 196 passed after the final conditional-field behavior.
- Final Chromium invitation suite: 29 passed, 3 intentional skips across
  390/768/1440/1920 px, with additional 320px checks.
- Final Firefox: 15 passed, 1 intentional skip (28.7s). Final WebKit: 15 passed,
  1 intentional skip (32.2s). Both cover desktop and mobile on the final code.
- Both themes, serious/critical axe checks, no-JavaScript review, lost save,
  failed list, concurrent revision conflict, long names, pagination and late
  replies are covered. Final form/dialog images were visually inspected.
- The broad screenshot test now runs each route independently, so an earlier
  mismatch cannot hide later pages. Initial run: 33 passed, 7 mismatches. Four
  are the intended invitation redesign; their actual images were inspected and
  copied individually to the existing baselines. Three unrelated differences
  remain: mobile generation and mobile/tablet profile (assistant/action and
  notification text). Those baselines were not changed. This is not a green
  full-product screenshot gate.
- Recheck of the four reviewed invitation baselines passed without updates
  (6.7s). No product source changes followed the broad screenshot run.
- Shell, gallery workspace and generation-repeat regressions: 68 passed,
  4 intentional skips on desktop and mobile (1.8m).
- Final PostgreSQL race tests for invitations, templates, access and queue policy
  passed: domain 1.020s, Store 1.953s, Gateway 2.297s.
- Final offline `go vet ./...` passed without output. Read-only `gofmt -l` on
  changed Go files was empty; `git diff --check` passed (only CRLF notices).

Artifacts: artifacts/invite-ui-final-chromium, invite-ui-final-firefox,
invite-ui-final-webkit, invite-ui-baseline-pages, invite-ui-baseline-verified and
invite-ui-regressions. The temporary PostgreSQL gateway-f10-ui-db-20260909 and
its dedicated network were removed after all database tests finished; network
inspection confirmed only the test database remained. The local-only preview
remains at http://127.0.0.1:18098/admin/invites, on the ordinary bridge network.

## Remaining Work

Subsequent local implementation of list filters, paging and effective-access
rows is recorded in [Access Lists](ACCESS_LISTS_2026-09-09.md). The remaining
items below describe the boundary of this earlier composer increment.

Invitation/user list filters, sorting, counts and pagination; profile tabs;
shared effective-access display wired to user surfaces; conditional per-user
training caps with actual admission/storage enforcement; full release/browser
matrix and deployment remain open. The old invitation history presentation is
not redesigned here, including its legacy inactive-family quota wording.
The three unrelated screenshot mismatches need reconciliation in D10, not an
automatic baseline refresh in this increment.
