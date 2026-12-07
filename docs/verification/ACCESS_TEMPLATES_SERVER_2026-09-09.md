# F10: Invitation Templates and Shared Access Settings

Subsequent invitation-composer work is documented in
[ACCESS_INVITATION_UI_2026-09-09.md](ACCESS_INVITATION_UI_2026-09-09.md).
The server-only scope and verification below describe the preceding increment.

Status: server implementation verified locally (Go/PostgreSQL, race, vet). This does not complete
F10 or D08. The existing invitation/profile UI has not been redesigned in this
increment. Production, agents, ComfyUI and GPU execution are unchanged.

## Contract

- `domain.AccessSettings` is a value snapshot of account capabilities and limits.
  It cannot contain an administrator role or mining-administration permission.
  Existing manual user edits retain the separate mining-administration field.
- Invitation creation and manual user access changes now use the same parser,
  normalization, validation and Store parameter adapters. Legacy field names,
  separate photo/video quotas, base video quality and queue-policy v1/v2 remain
  supported. Turning off generation removes dependent capability flags, but does
  not silently discard configured numeric limits.
- `User.EffectiveAccess(now)` distinguishes disabled/expired accounts from login
  lockout and preserves independent priority/mining preferences. Administrator
  service permissions bypass account quotas as in the runtime. This projection
  is account-wide, not an assertion of workflow/model policy or live capacity.
- Version-2 limit forms require an explicit `*_unlimited=on` checkbox or a positive
  numeric limit. A checked unlimited box wins over a stale numeric input. Forms
  without `limit_form_version=2` retain the previous blank/zero behavior.

## Persistence

Migration 83 adds `invite_templates`: bounded versioned JSON settings, display
name, monotonically increasing revision, creator/updater and timestamps. Names
are case-insensitively unique. The settings snapshot includes separate link TTL
hours, account lifetime seconds and activation count. No token or credential is
part of a template. Link TTL is 1-2160 hours; an account can be permanent or last
1-8760 whole hours after registration. The two lifetimes are independent.

Only a freshly authorized active administrator can list/read/save/delete a
template. Store writes lock the actor record and compare the displayed template
revision. Stale update/delete returns a conflict, rather than overwriting newer
settings. Removing the creating administrator retains the shared template with
a null actor reference. Applying a template must copy its settings into the form;
there is deliberately no live template FK on invitations or users. Later edits
or template deletion cannot mutate issued access.

The DDL is additive, but binary-only rollback is NOT supported: the existing
startup migration runner rejects applied versions newer than its catalog. A
binary that only knows schema 82 will not start after schema 83. Release must
prepare a verified pre-upgrade backup/restore and state the recovery-point loss;
do not delete migration records to bypass the check. No downgrade procedure or
production migration has been performed in this increment.

## HTTP

`/admin/invite-templates` uses the existing administrator router and also checks
the actor internally. Responses use `Cache-Control: no-store`; all bigint IDs and
revisions are decimal strings.

- GET `id`: exact saved settings, name, revision and update time.
- GET `q`/`offset`: literal, case-insensitive name search; consistent count and
  50-row pages ordered by name then ID. An out-of-range offset clamps to the last
  page. Includes built-in Photo, Photo and Video, and Training starting settings.
- POST `action=preview`: parses the existing invitation form and returns checked
  settings without creating a template, invitation, user, quota or job.
- POST `action=save`: creates a named template when `template_id` is absent/zero;
  updating requires the exact ID and current revision.
- POST `action=delete`: requires an ID and current revision.

POSTs require CSRF and a bounded form body with no query/body merging or repeated
fields. Invalid fields return 400, authorization 403, missing saved objects 404,
and revision/name conflicts 409. A transient database error does not claim a
successful mutation. Save/delete are audited. API endpoints never launch work.

## Verification

Addressed tests passed before the final full-suite run:

- Domain capability matrix against existing generation permission methods;
  disabled/expired/admin/login-lock states, independent limits and lifetimes.
- Real PostgreSQL save/readback, eight concurrent edits with one winner, stale
  delete, name collision, fresh authorization and 55-template pagination.
- Create invite from saved settings, update/delete template, register from the
  original invite, then manually override the user: all snapshot fields retain
  their intended values.
- Real HTTP save/read/preview/update/delete, CSRF, stale version, exact IDs,
  repeated query fields, explicit unlimited parsing and old queue-policy forms.
- Existing service, generation and training permission tests pass with the shared
  parser. Envelope migration and strict saved-payload decoding have additional
  tests included in the full run.

Full `go test -p 1 -count=1 ./...` passed with an isolated PostgreSQL 16 database:
database 22.386s, Gateway 91.092s, Store 27.690s, and all other packages passed.
The subsequent minor legacy-quality fallback and direct runtime-comparison test
are included in the final targeted race run, which passed: domain 1.021s, Store
1.943s, Gateway 2.247s. Final `gofmt -l` is empty; `git diff --check` passed.
`go vet ./...` passed without output. The isolated database and its empty test network were
removed after all PostgreSQL tests finished. No browser run was needed for this
server-only increment; the new UI still requires its own visual acceptance.

## Remaining F10/D08

The actual template picker/editor, shared effective-limit display, invitation
summary, explicit unlimited controls, preserved UI error state, user/invitation
filters/count/pagination, profile tabs and responsive/browser acceptance remain
to be implemented. Built-in settings are only API starting points until the
picker is connected. Additional per-user training caps remain conditional on the
roadmap requirement and must not be represented as enforced before integration
with admission/storage. No completion or deployment claim is made here.
