# Updates Workspace

Date: 2026-09-14. Scope: the D09 administrative Updates page. Local implementation
and verification are complete for the existing agent-backed page; this is not
completion of the F14 release coordinator, production deployment or D10.

## Page And Ownership

The audience is an operator deciding which component needs attention or an
update. Entry is the administrative navigation; the first decision is based on
the running Gateway build, component versions, check time and installation
eligibility. The existing Go templates, native forms, shared tokens and Lucide
icons remain the UI foundation. The visual direction is a quiet, unframed
component list, with diagnostics secondary to the actionable state.

- `admin_updates_view.go` owns the escaped page projection. Runtime Gateway
  build metadata is separate from source revisions reported by the host agent.
  Empty, stale, future-dated, unavailable, unconfigured and blocked evidence
  never counts as a confirmed current version or an install-ready component.
- Known queue/local-change/configuration blockers have concise human-readable
  reasons; complete agent diagnostics remain in escaped disclosures. Check
  timestamps, affected component names and command results stay visible.
- An install response error, including malformed JSON or an error response
  containing `available=true`, is an unconfirmed outcome, not an accepted or
  successful installation. A successful response means command processing
  returned; it does not claim every selected component was updated.
- The handler retains the existing direct/batch actions and agent implementation.
  It now rejects unknown actions, requires admin access and CSRF, bounds the form
  to 64 KiB and requires `confirm_install=1` for installation. Valid selection
  survives a confirmation error. A direct install still ignores batch checkboxes.
- `admin-updates.js` owns selection, select-all/indeterminate state, the exact
  target list in batch confirmation and the in-page submission lock. It adds no
  polling, SSE owner, background installation or automatic replay on pageshow.
  The original form and submitter are retained. With JavaScript, approval is
  supplied only after the shared dialog accepts; without JavaScript an explicit
  checkbox remains and is enforced by the server.
- `admin-updates.css` owns the responsive layout. Old Updates selectors were
  removed from `style.css`; both new assets are in real static routing and the
  asset-version inventory. Existing release/workflow links remain native GETs.

## Verified Gates

| Gate | Result |
| --- | --- |
| Full Gateway, updates and updateagent with real temporary PostgreSQL, race | Passed: 164.382 s / 1.178 s / 3.238 s |
| All Go packages, race, no database environment | Passed; SQL coverage is the separate gate above |
| JavaScript unit tests | 401 passed, zero failed/skipped |
| Chromium, final read-only baselines | 36 passed, 47.1 s |
| Firefox, final run | 36 passed, 51.1 s |
| WebKit, final run | 36 passed, about 1.3 min |
| New Chromium baselines | 8, followed by read-only verification |
| go vet, Windows amd64 cross-build, gofmt, diff check | Passed |

Browser coverage includes both themes, 390/768/1440/1920 viewports, 320/640/1280
long-content checks, serious/critical axe checks, exact direct/batch targets,
cancel with zero POSTs, a single accepted POST, selection retention, select-all,
native confirmation without JavaScript, unknown/empty/offline/stale states and
a deliberately pending request with a second synchronous submit attempt.
Desktop dark, mobile light and expanded long diagnostic images were inspected.

Artifacts are in `artifacts/admin-updates-ui/`. Final runs are
`chromium-readonly`, `firefox-final` and `webkit-final`. Initial long diagnostic
headings overflowed at 320/640 px; wrapping was fixed. An intermediate test tried
to query a locator during held native navigation, causing Playwright to wait;
it now captures state and attempts the second submission before navigation,
then verifies the actual request count. Final assertions were not removed.

## Limits And Cleanup

The page still invokes the existing update-agent operations. It does not provide
a durable operation journal, crash reconciliation, cross-process idempotency,
installation recovery, coordinated backup, activation or migration-aware rollback.
The in-page duplicate-submit guard is not a claim of durable exactly-once
installation. Explicit browser POST resubmission remains a native browser action;
the page offers a GET link to obtain new state without replaying installation.
These lifecycle requirements remain open in F14. Compatibility links are not
proof that the database, models or rollback path have passed release preflight.

No real software installation or production restart was performed in this block.
All required command sessions finished. The isolated PostgreSQL used a 2 GiB
tmpfs, no application volume, and was auto-removed after identity/label checks.
No image or volume was created; Docker remains at 13 images and 8 volumes, with
one local preview. The earlier VHDX compaction/UAC limitation is unchanged.
