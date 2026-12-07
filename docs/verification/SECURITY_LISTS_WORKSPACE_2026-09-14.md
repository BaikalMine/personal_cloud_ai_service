# Audit And Admin Session Workspaces

Date: 2026-09-14. Local D09 implementation; no application deployment,
production session revocation, production database change or Docker outage.
The overall product and redesign plans remain open.

## Scope

- Audit search, exact action/object filters, inclusive UTC date inputs, sorting
  and 50-row pages replace the previous 250-row display cap. Page links retain
  an exclusive timestamp cutoff; refresh takes a new cutoff.
- Session search, validity filters, stable activity/ID ordering and 50-row pages
  replace the previous 200-row display cap. Actual session/idle expiry and
  disabled/expired accounts determine validity. Current session is identified
  by a server-side hash comparison; no token hash is rendered.
- Counts and rows share a read-only repeatable-read transaction. Out-of-range
  page offsets are clamped to the last page; malformed/ambiguous filters fail
  before queries or mutations. Search treats percent/underscore literally.
- Long JSON, User-Agent, request and correlation IDs are escaped native
  disclosures. JSON indentation preserves integers above JavaScript precision.
- Native GET filters, page controls, empty/error states and both themes use
  the shared shell and tokens. Additional audit filters are collapsed until
  opened or already selected, so mobile users reach results sooner.
- CSV remains the entire retained journal before the cutoff, not current list
  filters/page. UTF-8 BOM, filename convention and all nine existing columns
  remain unchanged. Direct admin access checks now also protect the exporter.
- Revoke requires admin, POST, CSRF and exactly one explicit confirmation.
  DELETE RETURNING provides the removed token hash for immediate matching local
  WebSocket closure. Repeated deletion reports absence without duplicate audit.
  Own-session revocation clears its cookie and redirects to login.
- Shared confirmation retains the original form/submitter. The page controller
  permits one native submission, blocks duplicates and performs a GET on
  bfcache restoration. Without JavaScript, explicit confirmation checkboxes
  remain usable. Unknown mutation outcomes disable further actions until read.

## Verification

- Marked tmpfs PostgreSQL: `security_lists_d09_ephemeral`, marker
  `security-lists-d09-20260914`. The test checks both before migration/reset;
  arbitrary TEST_DATABASE_URL databases are not eligible for this fixture.
- Integration evidence: 317 audit records and 206 valid sessions traversed
  without gaps/duplicates, same-timestamp ordering, literal search, exact
  filters, date boundaries, offset clamp and all four inactive causes.
- HTTP/handler evidence: full CSV beyond visible filters/page, nine columns and
  BOM, precise cutoff, access/CSRF/confirmation guards, duplicate revoke,
  unrelated WebSocket survival, own-session logout, actual HEAD responses and
  explicit read/unknown-write failures.
- Final focused security/export/frontend race tests, count 2: PASS (3.560 s).
- Full Gateway/Store race regression with real PostgreSQL: PASS
  (171.328 s / 45.685 s). Fixture cleanup prevents cross-test contamination.
- Full `go test -race -p 1 -count 1 ./...`: PASS. Its database-dependent cases
  skip without TEST_DATABASE_URL; the separate database run above supplies SQL
  regression evidence. Release package completed in 161.107 s.
- JavaScript regression: 406 passed. `go vet -p 1 ./...` and Windows amd64
  build: PASS.
- Final compact-list matrix: Chromium 64 PASS (1.4 min), Firefox 64 PASS
  (1.7 min), WebKit 64 PASS (2.0 min): 192 executed scenarios, no skips/retries.
  Coverage includes 390/768/1440/1920 widths, both themes, serious/critical axe,
  pagination, CSV, long values, 320/640/1280 reflow, 200% zoom, errors, current
  session confirmation, one native POST, bfcache GET and no-JavaScript forms.
- Sixteen Chromium baselines matched read-only; representative desktop/mobile
  renders in both themes were also visually inspected.
  Eight audit baselines were intentionally refreshed after compacting the
  additional filters. Final artifacts under `artifacts/admin-security-ui/`:
  `chromium-compact-verified`, `firefox-compact-verified`,
  `webkit-compact-verified`.
- Metrics regression: 40 scenarios per browser passed in the preceding
  `chromium-verified`, `firefox-verified`, `webkit-verified` combined runs
  (104 PASS each). The later compact-filter change is scoped to security pages.
  This supplies 120 Metrics executions in addition to the 192 final list tests.
- Final gofmt and full-worktree diff whitespace checks: PASS. All required
  command sessions have completed.

## Corrections Found During Verification

Initial Chromium checks found missing roles on disabled pagination links and
a legacy minimum table width at 200% zoom. Role semantics, page-local minimum
width and container-aware reflow corrected both.

The first extended SQL run used ResponseRecorder to test HEAD suppression.
That recorder does not model net/http's network suppression of the body; the
test now uses a real httptest HTTP server and verifies actual HEAD responses.
The complete Gateway/Store regression was rerun successfully.

WebKit cannot fulfill a mocked redirect through the same interception used by
Chromium. The submission test now releases the held native POST to the real
preview handler and observes its 303 redirect. A separate no-JavaScript mobile
failure exposed missing root scroll padding without the JS-added shell class;
page-scoped CSS now provides that padding. All eight focused WebKit native-form
checks passed after correction.

Preview logs also exposed incomplete rendering of the previous empty Metrics
fixture: untyped nil collections reached template len calls. Typed empty slices
fix the preview only; the browser test now verifies later page sections too.
Production Metrics data models already use typed slices.

## Boundaries

Preview data is synthetic. Real deletion and socket assertions use only the
marked disposable database and in-process pipe connections. The UI lock does
not introduce a distributed exactly-once coordinator. CSV still follows the
existing streaming behavior. No session CSV format was invented.

Suggestions, profile/settings, authentication/invitation and error pages remain
in D09. Cross-product D10 acceptance and the controlled production release remain
open. Docker compaction remains pending actual Windows UAC confirmation.

## Resource Cleanup

Disposable database container
`78cccb25386a1ee2eab7ef9f41ed73210db8243014db71b4f376c4a0e94eccbd`
was stopped only after revalidating its ID, label, network isolation, tmpfs and
auto-remove setting. It is absent from the final inventory. All test containers
used cached images and --rm; no new image or persistent volume was created.

Final Docker inventory: 13 images, 9 containers (7 active, including the one
intentional preview), 8 volumes, 104 build-cache records. The reusable Go build
cache grew during verification; VHDX file length stayed 54,268,002,304 bytes.
Categories share storage and are not additive physical usage measurements.

Gateway login on 8090/8091, native ComfyUI on 8188 and both security previews
returned HTTP 200. The empty Metrics preview returned a complete HTML document,
and the current preview log has no template errors. Production containers and
native ComfyUI were not restarted. Preview remains on loopback port 18095.
