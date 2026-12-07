# F14 Restricted Candidate Validation - 2026-09-12

Status: implementation and local verification of the candidate validation window,
authenticated route smoke and owner-session database observation. This is not a
managed installer, production deployment or complete F14 acceptance. No live
production Gateway, installed agents, ComfyUI or real GPU workload was changed.

## Database And Process Boundary

The existing durable runtime fence remains active throughout validation. A new
session-scoped advisory lock is a positive validation grant held by the same
controller backend, in the same database, as the controller ownership lock. A
grant in another database cannot admit a candidate. The controller must first
own the exclusive runtime lock; `AllowValidationConnections` then grants the
window and yields only that exclusive runtime lock.

Every candidate physical connection takes the normal shared runtime lock before
checking the operation, actual epoch, candidate manifest hash, token hash and
live validation grant. Ordinary Gateway/worker connections remain fenced. No
new migration was added, and migration 93's identity was not rewritten.

`TryQuiesce` revokes the validation grant before trying to reacquire exclusive
runtime ownership. Candidate pools, including idle connections, must close
before it succeeds. Controller close or backend loss revokes the grant without
clearing durable state. An HTTP request already admitted can finish; revocation
is not cancellation of in-flight handlers. The gate is rechecked at each later
request, including reuse of an already-open candidate pool.

`MigrateOnConnection` keeps migration work on the exact supplied connection.
`RequireCurrentSchema` checks exact version/name/checksum identities without
applying migrations or repairing bookkeeping. `InspectDatabaseOnConnection`
provides the existing read-only repeatable-read workload observation on that
same physical session. Its caller must use `WithQuiescentConnection`; the
observation itself is not a lock-ownership assertion or installation permit.

## Gateway Validation Mode

`RELEASE_VALIDATION_MODE=true` requires exact operation credentials and explicit
literal-loopback public/admin listeners with nonzero ports. Stray validation
credentials in normal mode, hostname/wildcard listeners, and combining validation
with restore-drill mode are rejected. See the release runbook for variable names.

This mode never upgrades its own privileges or becomes a normal process. It
checks the current schema, skips migration/bootstrap/startup cleanup and all
background work, strips configured upstream URLs and tokens, disables pprof and
uses its own temporary media spool. Request-triggered classification also stays
disabled. Configured production spool contents are not used or cleaned.

Both listeners require a single exact `X-Gateway-Release-Token` plus a live
database grant before the ordinary handlers. The allowlist covers selected real
HTML pages, static assets, health and validation metadata, and normal login/
logout. Workload submission, proxying, downloads, streams, permits and ordinary
mutations return 503. Every response, including static/HEAD, is `no-store`.
`/readyz` remains 503; validation metadata says `production_ready=false`.

The operator token does not replace password authentication, user authorization
or CSRF. Login/logout retain their real database effects: sessions, audit events,
password upgrades and login bookkeeping where applicable. This is intentionally
not a read-only SQL account or a general read-only application mode.

## Reusable Smoke Tool

`release-tool --mode validation-smoke` calls `release.SmokeValidation`. It reads
credentials only from the explicit operator environment and does not load `.env`.

- Verify the exact manifest bytes against the operation hash and verify every
  package file before making HTTP requests.
- Require literal-loopback HTTP(S) origins, the same hostname/scheme, distinct
  nonzero ports and no other URL parts. Normalize address/port spelling before
  checking distinct listeners. Disable proxy lookup and redirects, preserve TLS
  verification and bound total/request time, response headers and response bodies.
- Check both listeners' operation and exact Gateway build/platform/contracts
  before sending the account password. Require explicit false readiness.
- Check token enforcement, non-production readiness and normal login enforcement.
- Log in with a designated existing admin account; inspect nine real HTML routes
  and the authenticated administrative build report. Check structured document
  roots and positive account ownership where available, not just status 200.
- Confirm selected real mutation, proxy, GPU-permit and stream routes are denied.
- Log out using the rendered CSRF and replay the old cookie to verify that the
  server invalidated the session, not merely cleared the browser cookie.

Reports bind the token-free operation ID, epoch, candidate manifest hash and
candidate build. They contain stable per-check results and timestamps, never
passwords, operation tokens, cookies, CSRF tokens, URLs or response bodies.
Failed/ambiguous cleanup remains `unconfirmed`; it cannot count as success.
`scope=candidate_route_smoke` and `deployment_authorized=false` remain explicit.
These reports are observations, not signatures or proof of running image bytes.

The actual-process integration fixture uses a real stamped Gateway executable
and real CLI. Its source/image archives remain synthetic; it is not an OCI
installation or a replacement for the full release deployment/rollback drill.

## Gallery Regression Discovered

The real Gateway smoke found that the gallery template used `.User.ID`, while
its handler supplied `.CurrentUser`. This rendered an empty owner and selected
the shared `none` browser-state key across accounts. The handler also omitted
the gallery training capability flag.

The template now uses the actual current user; the handler passes the admin-or-
training permission. Real PostgreSQL tests assert separate ordinary/admin owner
attributes and training permissions. The browser additionally refuses to read
or persist gallery state when a valid owner ID is absent. Preview fixtures now
match the admin capability. No gallery CSS or layout was changed.

Browser regression covers current owner state, stale unowned/other-account
state, invalid owner, reload, media/inspector/comparison, import recovery and
accessibility. The focused Chromium run passed 38 tests with two intended
viewport skips. Desktop light, mobile dark and 320px transfer-dialog screenshots
were inspected; media and controls rendered without incoherent overlap. Artifacts:
`artifacts/f14-validation-gallery-20260912`.

## Verification

- Full `go test -p 1 -count=1 -timeout 240s ./...` against isolated PostgreSQL:
  passed; database 53.764s, Gateway 121.839s, release 9.795s, store 44.367s.
- Final release/preflight/CLI selection with `-race -p 1 -count=2`:
  passed; release 30.578s and CLI 1.025s. This includes the last distinct-listener
  guard and token-free operation/candidate report assertions.
- Earlier two targeted race passes of runtime fence, validation, migrations,
  restore-drill and gallery paths passed in database 113.521s, release 12.655s,
  config 1.649s and Gateway 6.531s. The later owner-connection additions were
  separately included in the final release race pass above.
- `TestComfyGPUProtocolIntegration`, explicitly enabled with
  `COMFY_GUARD_TEST_PYTHON=python3`, passed in 2.169s. It uses a real Python
  protocol fixture, not real GPU execution. The full Go run did not enable that
  optional variable, so its optional skips are not counted as guard evidence.
- All 371 JavaScript module/contract tests passed; no skips.
- Focused gallery browser verification: 38 passed, two intended viewport skips
  in 33.2s. This is not a new full-project/browser/theme matrix.
- Final `go vet ./...` and Windows/amd64 cross-build of `./...` passed. This is
  not native Windows database/process acceptance.
- `scripts/test.ps1` PowerShell parsing and `git diff --check` passed. The latter
  emitted existing LF/CRLF conversion warnings, not whitespace failures.
- Final targeted `gofmt -l` returned no changed files. Earlier broad formatting
  inspection also listed two untouched legacy migration tests; those unrelated
  files were not reformatted.

`RELEASE_TEST_PACKAGE` was not set. The old September 10 fixture contains catalog
92 and was not relabelled as a current catalog-93 release. Its old packaged CLI
is not counted as acceptance of the new mode. The current CLI/Gateway integration
builds its own stamped executable and separate synthetic fixture as described
above. No hosted CI run or deployed package is claimed.

All test processes completed. The isolated gallery preview and disposable
PostgreSQL containers were removed by exact identity after checking their network
isolation, absent published ports and temporary storage. Source, shared build
caches, saved test artifacts and the unrelated earlier preview were preserved.

Earlier targeted evidence includes wrong identities/tokens/epochs, stale or lost
controller grants, cross-database grants, exact schema mismatch without repair,
unchanged production spool sentinel, no bootstrap/expiry cleanup, no dispatched
work and zero calls to configured spy upstreams. The actual CLI test verifies
zero remaining sessions after smoke and a still-active durable fence afterwards.

Negative smoke fixtures cover missing readiness, wrong builds/contracts,
unknown metadata fields, redirects, oversized/cacheable responses, missing auth,
wrong page owner, incomplete HTML, denied admin access, admitted mutations, lost
grant, missing logout acknowledgement and a server that fails to revoke a session.
Invalid packages never reach HTTP, and mismatched metadata never receives a
password. Distinct-listener and operation-report bindings have dedicated tests.

The owner-session preflight test deliberately limits the pool to one connection:
the old pool API times out while the controller owns it; the new connection API
succeeds without changing backend PID or releasing exclusion. A closed supplied
connection cannot reconnect through the healthy pool.

Initial failures were retained as test-development evidence: an invalid synthetic
operation ID was corrected to the protocol's 32 lowercase hex characters; Go
refused to overwrite a placeholder non-object binary, so the real-process fixture
removes only its own temporary placeholder before building. The gallery's
missing owner/capability first failed the real admin/user regression and then
passed after the production binding fix. No screenshot baselines were rewritten.

## Remaining F14 Work

See [coordinator implementation boundary](RELEASE_COORDINATOR_DESIGN_2026-09-12.md).
Verified package/runtime/database binding, persistent host operation ownership,
targeted process control, coherent backup/prepared restore, activation,
migration-aware recovery and the complete real release drill remain open.

The new smoke is wired into the existing PostgreSQL CI stage without removing
workflow or screenshot gates. That does not constitute a hosted CI run, an
installed release or production acceptance. F15, D10, real GPU/quality acceptance
and the other unfinished roadmap requirements remain separate work.
