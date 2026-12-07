# Release Metadata And Compatibility - 2026-09-10

Status: the identity/read-only compatibility portion of F14 is verified locally.
F14 as a whole is NOT accepted. No production deployment, agent installation,
ComfyUI restart, GPU/mining operation or live database change was performed.

## Implemented Boundary

- `internal/buildinfo` records the running artifact's version, revision, build
  time, modified state, Go version and platform. Linker stamps take precedence;
  embedded Go VCS metadata is a fallback. Environment/current checkout values
  are never consulted. VCS commit time is not presented as build time. Missing
  or invalid identity remains dev/unknown, not a fabricated release.
- Six executable entry points accept `--version-json` before configuration,
  database connections or service startup. Linux's unsupported system-monitor
  stub is unchanged; the actual Windows monitor reports its build.
- Authenticated `/v1/build` routes use the existing update/training/mining
  token boundary. Windows monitor uses its existing token validation. Inference
  exposes the same read on its existing internal-only readiness listener;
  it does not gain a new public binding or run a readiness/storage probe.
- Contract metadata describes implemented APIs, not whether they are currently
  enabled or ready. Compare requires the expected component, schema and exact
  known contract versions. Additive contracts are accepted. Matching commit
  hashes alone are not compatibility evidence. Old 404 responses are unknown.
- Admin GET `/admin/release` and `/admin/release/status` read five configured
  peers concurrently, with a two-second timeout and 16 KiB limit per peer.
  Requests cannot select a URL, token or action. No redirects, application
  retries, operation calls or polling are added. Responses exclude configured
  private endpoints/tokens and use no-store. JSON is an explicit download.
- The page separates runtime identity, API compatibility and actionable errors.
  Details reveal commit, build time, source modification and contracts. Native
  refresh and disclosure work without page-specific JavaScript. Both themes
  reuse the current shell and role tokens. The updates page links here and
  labels Gateway's legacy checkout version as host source, not installed code.
  Previous unconditional safety claims about installation/rollback were removed.

Identity is self-reported metadata, not a cryptographic signature or an assertion
that an artifact matches a trusted release manifest. Compatibility is not service
health, database compatibility, GPU readiness or authorization to install/rollback.

## Evidence

- Full Go `go test -p 1 -count=1 -timeout 240s ./...` passed, including real
  Python guard fixtures. No `TEST_DATABASE_URL` was provided: PostgreSQL tests
  were skipped, and no new database acceptance is claimed for this DB-free work.
- Final buildinfo and Gateway race suites passed twice. Auth tests cover no/wrong
  token, admin/user/anonymous, allowed/denied LAN, GET/HEAD/POST boundaries,
  unexpected query, no private configuration in output, concurrent reads and
  cancellation. Nil controller fixtures prove metadata never invokes operations.
- Contract tests bind Comfy/training storage to their actual protocol constants,
  mining fencing to authenticated `/v2/session`, and inference to `/healthz`.
  An initial test used a nonexistent mining URL and was corrected; final race
  rerun passed. Contract values for unversioned legacy APIs are metadata v1.
- Native Windows `TestMonitorBuildAuthentication` passed three times.
  Six synthetic Windows artifacts were stamped with `fixture-2026.09.10`, a
  synthetic revision, fixed timestamp and `modified=true`. The new
  `scripts/test-release-metadata.ps1` ran each in an empty temporary directory,
  verified exact metadata, required successful exit, empty stderr and no startup
  state. PowerShell's automatic JSON date conversion initially caused a false
  mismatch; UTC normalization fixed the test. Final six-artifact run passed.
- `go vet ./...`, Windows amd64 CGO-disabled `go build ./...` and 14 existing
  frontend contract tests passed. No snapshot baselines were updated.
- `tests/ui/release.spec.cjs`: Chromium 16, Firefox 16 and WebKit 16 passed.
  Both themes, 390/768/1440/1920 widths plus 320 px; keyboard disclosure/refresh,
  report download, updates entry, all displayed error states, no mutation
  requests, viewport overflow and axe serious/critical findings (zero).
  Desktop dark expanded and mobile light 320 px screenshots were inspected.
  A final CSS wrapping refinement was covered by Firefox; it does not change
  the normal-text screenshot composition. Server navigation mapping was covered
  by the final Gateway tests; preview has the same mapping.

Preview: `http://127.0.0.1:18120/preview/release`, synthetic data only.
Artifacts: `artifacts/f14-release-ui`, `f14-release-webkit`, `f14-release-firefox`,
`f14-monitor-tests.exe` and `f14-cli-fixtures` (all test-only, not release files).

## Required Next F14 Work

1. Packaging is now verified locally in
   [release artifact evidence](RELEASE_ARTIFACTS_2026-09-10.md): validated stamps,
   immutable image identities and hashed manifests. Default Docker builds remain
   explicitly development/unknown. This is not yet a production release.
2. Managed component-scoped preflight/install/smoke with declared restarts and
   explicit database compatibility. Gateway-only operations must use no-deps
   semantics and must never restart user-run ComfyUI.
3. Replace or gate the legacy Gateway updater's git-reset/rebuild rollback:
   binary-only rollback is allowed only for compatible schema; otherwise use a
   prepared, verified restore. The existing install path is not made safe merely
   by exposing this report. No automatic installation was exercised here.
4. The [release runbook](../RELEASE_RUNBOOK.md) now covers build/verify/compare;
   deployment procedures and CI integration remain open. Existing screenshots and
   workflow fixture jobs remain intact; metadata is not full release smoke.

F15, D10, earlier real-GPU/quality acceptance and rollout also remain open.
