# Account Settings Workspace

Date: 2026-09-15. Scope: D09 own profile/settings, notification preferences,
effective access/quotas, own password and own active sessions. This is a local
implementation and verification checkpoint, not production deployment or full
D09/D10 acceptance.

## Implemented

- One account navigation with Profile, Notifications, Access and limits,
  Password and Sessions. The existing creator/administration shell stays in
  place, including private administration navigation. Old profile hash links
  provide a link to the corresponding settings tab.
- Native profile POST preserves submitted non-secret values after validation
  and uniqueness errors. Only administrators may change their own username.
  Email normalization and explicit clearing remain supported. Unknown database
  writes disable resubmission and offer a fresh GET.
- Theme selection uses the existing theme owner and cookie. A CSRF-protected
  POST provides the no-JavaScript fallback. Browser-local sensitive-content
  preference reuses app.js; it does not change ComfyUI/OpenWebUI themes.
- Notification settings reuse the existing browser-permission controller and
  store normalization. The native redirect selects the notifications tab;
  JSON clients retain their response contract. Failed reads are not replaced
  with fabricated default preferences.
- Effective account capabilities, account deadline, image/video daily and
  total remaining quota use existing domain/store owners. Daily quotas retain
  the Moscow calendar boundary. Retained proxy-request statistics are shown
  separately from generation quotas. No individual training quota is invented.
  Administrator queue priority and mining preference remain independent.
- Password fields have independent visibility controls, correct autocomplete,
  field-linked errors and no echoed values. Native success redirects to GET.
  Password update and deletion of other stored sessions now commit in one
  transaction; an exact verified-hash comparison prevents a competing change
  being overwritten. Current and foreign sessions remain intact. Related
  locally tracked WebSocket connections are closed after successful commit.
  This does not claim a new cross-process live-session invalidation protocol
  or resolution of a concurrent login already in flight.
- Own sessions use the existing owner-scoped repeatable-read paging query:
  50 rows per page, literal IP/device search, current/others and deterministic
  activity ordering. Displayed validity is the minimum of absolute, idle and
  account deadlines. Long device information stays in native details.
- Session revoke requires explicit confirmation, enforces ownership and refuses
  the current session. Revoke-others includes sessions hidden by a filter and
  preserves the current browser. Shared confirmation, native no-JS checkbox,
  duplicate-write prevention and canonical GET on history restore are retained.
- New CSS/JS assets are registered and versioned. Layout responds to container
  width, including 200% CSS zoom; no framework, dependency or schema migration
  was added.

## Evidence

| Check | Result |
| --- | --- |
| New Chromium account scenarios | 80 PASS |
| New Firefox account scenarios | 80 PASS |
| New WebKit account scenarios | 80 PASS |
| Final Chromium, read-only snapshots | 88 PASS: 80 new + 4 previous profile + 4 admin-shell |
| Previous draft/priority/profile/notification regression | 13 PASS, 3 expected desktop-only skips |
| New visual baselines | 40: five surfaces, two themes, four viewports |
| Previous profile baselines | 4 updated after redesign; prior two stale text snapshots resolved |
| JavaScript suite | 421 PASS |
| Full Go suite | `go test -race -p 1 -count 1 ./...` PASS |
| PostgreSQL Gateway/store regression | PASS, 172.195s / 52.675s |
| Final account PostgreSQL gate | `-race -count 2`, PASS, 11.302s |
| Go vet / Windows build / diff check | PASS |

The new browser suite covers 390/768/1440/1920px, both themes, 320px, long
unbroken values, 200% zoom, field recovery, denied notification permission,
native POST/redirect, duplicate submission, confirmation cancellation,
pagination beyond 50, read failures, uncertain writes and no-JavaScript use.
Serious/critical axe findings are checked on each of the five new surfaces.
Representative desktop/mobile/tablet screenshots were visually inspected;
the complete snapshot set was then matched without write access.

PostgreSQL tests verify the disposable name and server marker before migration
or truncation. They cover role boundaries, normalization/clearing/conflicts,
CSRF/body limits, theme allowlist, quota-read failures, JSON compatibility,
108 owned sessions with a separate foreign owner, page clamping/literal search,
current/foreign revoke refusal, confirmed revoke, WebSocket closure, injected
DELETE failure rolling back the password, stale-hash rejection and exactly one
winner from two concurrent password changes. The final account gate passed
twice. No working database was used.

Two initial failures were corrected: a test password collided with an HTML id,
and a browser test incorrectly required a denied permission checkbox to stay
checked. A real layout defect was also fixed: fixed-width session filters
overflowed by 228px at 200% zoom; container-based layout passes in all engines.

Artifacts: `artifacts/account-pages-ui/`, with `chromium-fixed`, `firefox`,
`webkit`, `chromium-baselines`, `chromium-old-profile-baselines`,
`chromium-regression` and `chromium-final`. Initial failing evidence remains
under `chromium-initial` and `sessions-zoom-before.png`.

## Runtime And Cleanup

Docker API was already restored when this continuation began. No socket file
removal, factory reset, production deployment or new UAC attempt was performed.
The six original production container identities were retained. Gateway login
on 8090/8091 and native ComfyUI on 8188 returned 200; protected proxies on
8088/8089 returned the expected unauthenticated 401.

The tmpfs PostgreSQL fixture
`1cac70f764ad0c368423a53d9669009b453c0a8c621977ae775a366e3620ff08`
was stopped after all database checks and auto-removed. It used no application
volume or exposed port. No new Docker image or persistent volume was created.
All 13 retained image identities were checked; they remain application/runtime
or reusable test images, including the digest-pinned untagged Node image.
Unused build cache older than 48 hours reclaimed **245.8 MB**.

The isolated read-only-source preview remains available at
`http://127.0.0.1:18095/account/profile`, container
`f6ba583f7df5281535fc5872f0153707abeb960614a2914b50c8fbc8f98b42b0`.
It uses cookie-scoped fake values and no working database. All required test
command sessions have terminated.

Physical Docker compaction is **not complete**. The Windows token is still
non-administrative and the VHDX remains **54,268,002,304 bytes (50.54 GiB)**.
Build-cache reclamation is not a physical VHDX saving. A new coordinated offline
attempt needs actual Windows UAC approval; the two cancelled 14 September
helpers must not be reused. See `DOCKER_STORAGE_MAINTENANCE_2026-09-14.md`.

## Remaining Scope

This closes the local own-account implementation block. Whole-product theme,
permission/browser/usability acceptance, remaining D02/D03 work, F14 managed
release, F15 extended collections, real GPU/quality/agent acceptance and
approved deployment remain open. No overall-plan completion is claimed.
