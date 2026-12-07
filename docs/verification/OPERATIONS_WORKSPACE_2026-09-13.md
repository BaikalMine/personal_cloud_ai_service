# Operations Workspace

Date: 2026-09-13. Scope: the real Gateway `/admin` screen, its read endpoint,
GPU summary, refresh lifecycle, existing chart, and isolated UI fixtures.
This is local acceptance of one D09 surface, not completion of D09 or rollout.

## Implemented

- Actionable issues appear first, followed by the four Gateway GPU work kinds,
  active generations, dependencies, workflow compatibility, maintenance,
  storage, recent failures, and host history. Sections are unframed and use the
  existing tokens, shell, Go templates, vanilla JS, and Lucide refresh control.
- `Store.AdminGPUOverview` counts the primary resource in one SQL statement.
  Running, reserved, unconfirmed, eligible waiting, and ineligible waiting are
  separate. Expired holders remain unconfirmed; expired intents, cancellation,
  disabled/expired/missing owners never inflate the eligible queue. No tokens,
  payloads, external IDs, or raw GPU records are read into this summary.
- Unconfirmed work is an actionable critical item. Zero counts describe
  recorded Gateway work only; they do not prove physical GPU availability or
  absence of external ComfyUI/Ollama work. No admission or cleanup policy changed.
- `GET /admin/operations/overview` requires admin access, rejects other methods,
  sets no-store, bounds collection to 20 seconds, and returns an escaped
  `admin_operations_snapshot` fragment plus the existing SystemOverview.
  Full internal Operations/lease structs are never serialized into JSON.
- `operations.js` owns one coalesced read, a 25-second abort timeout, visible
  10-second / hidden 60-second scheduling, bounded failure backoff, and manual
  retry. Jobs, attention, workers, dependencies, storage and metrics now update
  together; resolved jobs disappear and newly failing workers become foreground.
- Unchanged links retain focus, open worker details remain open, and chart
  series choices survive refresh. If a focused item disappears, refresh is the
  recovery target. Transient failure keeps the last snapshot with a visible
  stale-data message. Redirect/401/403 clears private page content, stops reads,
  and provides a login link. Pagehide aborts/discards late work; bfcache return
  waits for the old read to settle before refreshing.
- `app.js` remains the chart renderer, but does not start its legacy system
  poll on Operations. Missing host data clears gauges. The capped online-user
  list reports a lower bound at 100, and no completed/failed jobs shows no
  success percentage. SVG marker groups have an explicit accessible role.

The response is an assembled observation across existing data sources, not a
single cross-service transaction. Component timestamps remain visible. The
existing system metric fallback can record an initial host observation; this is
not a claim that every collector performs zero database writes. No work is
submitted, cancelled, retried, admitted, or released by the new read model.

## Verification

- Real PostgreSQL, twice with race: new GPU summary, real HTTP fragment response,
  expired-holder attention and its disappearance after release, template escaping,
  access/method restrictions, and maintenance/template regression passed.
  Store 2.177s; Gateway 2.711s.
- Full affected packages with PostgreSQL and race passed: Gateway 178.543s,
  Store 46.386s. This preceded only the removal of the unused dashboard AdminStats
  query and final visual/ARIA refinements.
- Full `go test -race -p 1 -count 1 ./...` without a live database passed after
  that Go change. Gateway 6.296s; release 156.165s. Database-dependent scenarios
  are covered by the separate PostgreSQL run, not by skipped tests in this run.
- All 378 JS tests passed on the final source, including seven new controller
  tests for coalescing, backoff, access loss, late JSON/bfcache and timeout.
- `go vet ./...` and Windows amd64 `CGO_ENABLED=0 go build -p 1 ./...` passed.
  Cross-built programs were not installed or executed.

## Browser Acceptance

| Gate | Coverage | Result |
| --- | --- | --- |
| Chromium operations + live regression + existing dashboard | 390/768/1440/1920 | 58 pass, 6 intentional skips |
| Final Chromium after tablet refinement, including unchanged-baseline comparison | 390/768/1440/1920 | 38 pass, 6 intentional skips |
| Firefox operations | 390/1440, plus final 768 | 17 + 8 pass, 1 + 1 intentional skips |
| WebKit operations after ARIA fix | 390/1440, plus final 768 | 17 + 8 pass, 1 + 1 intentional skips |

Skips only avoid repeated extra-width checks and the old desktop-only interaction
case. Both themes, no-JS rendering, chart toggles, focus/disclosure retention,
dynamic jobs/workers, empty host metrics, offline recovery, access revocation,
concurrent reads, pagehide, malformed fragments and long names were exercised.
Additional widths 320/640/1280 passed; 640 is the layout-width equivalent of
1280 at 200%, not a native browser zoom measurement. Serious/critical axe and
viewport/text overflow checks passed. Rendered desktop, mobile and tablet
screenshots were visually inspected; the tablet GPU columns were refined from
four to two after inspection. Four intentional dashboard PNG baselines were
updated and then verified without rewriting them.

After the final empty-state copy correction, all four dashboard baselines and
all four dynamic-empty-state cases passed again (8/8, `empty-final`). Empty
generation lists no longer imply executor readiness; absent worker data is
reported as unavailable rather than healthy. Go formatting and diff whitespace
checks passed.

Artifacts are under `artifacts/operations-ui/`: `chromium-accepted`,
`chromium-tablet-accepted`, `firefox`, `firefox-tablet`, `webkit-final`, and
`webkit-tablet`. Earlier failing runs are retained in separate directories.

## Corrections Found

Initial tests caught incomplete test GPU requests, an invalid test-only release
transition, and untyped empty preview slices. Browser checks found lost focus
from disabling the refresh button and WebKit's rejection of aria-label on a
role-less SVG group. These were corrected, not waived. The broader race run
also exposed an old maintenance test cancelling before result publication;
it now waits for the registry's successful result before testing shutdown.
Runtime maintenance execution was not changed.

## Deployment Boundary

Production services, installed agents, GPU workloads and Windows ComfyUI were
not stopped or upgraded. Existing reusable Docker images/caches were used;
no new image was built. Test runners are auto-removed, the PostgreSQL fixture
used only tmpfs with no published ports or external network and was removed
after all database tests completed. One preview
is retained at `http://127.0.0.1:18095/preview/admin` with synthetic data.
Offline Docker VHDX compaction still awaits permission for service downtime.
Remaining D09 routes, full D10 usability/role matrix, real GPU acceptance,
F14 release orchestration, F15 and production rollout remain open.
