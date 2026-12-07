# Shared Live Updates

Status: checked locally, including full tests, browser matrix, vet and Windows
build. Production was not changed. This is F12, not completion of the full
product/redesign roadmap.

## Scope And UX Gate

- Surface: existing generation, task, notification and admin-content workspaces.
- Impact: transport/lifecycle only; existing layouts, controls and focus remain.
- User task: leave work running, return to current state, and recover a connection
  without repeating a generation, cancellation or other mutation.
- Risks: stale reads hiding newer state, reconnect storms, lost browser notices,
  expired sessions continuing to stream, and hidden tabs issuing frequent reads.

The shared native-template/CSS/JavaScript foundation is unchanged. No new runtime
dependency or message broker was added. Browser-notification delivery remains
available while hidden; optional summary polling slows to 120 seconds.

## Server

One lazy process-local hub serves all four existing SSE routes. It deduplicates
active session hashes, queries at 750 ms, and uses one SQL statement per batch of
at most 256 distinct sessions. The same statement reads session/account validity,
role/task permissions and revisions. It never touches session last-seen time.
Generation now uses the existing owner task revision in both HTTP list responses
and SSE. Another user's generation no longer invalidates this user's job list;
other task families for the same owner can still invalidate it. Notification and
task revisions remain owner-scoped; admin-content revision is intentionally
global. No database migration or revision-history rewrite was needed.
Raw cookies and content do not enter the hub. Each subscription has one pending
snapshot, replacing old snapshots rather than queuing them. Writers remain
per-request, with a five-second write deadline and a 15-second heartbeat.

Registration waits for the next shared poll, including the initial authoritative
snapshot. Owner/cookie mismatch and topic permission mismatch are rejected.
Missing/expired/revoked/disabled sessions and permission changes close streams on
the next completed poll. SQL failures close affected streams and impose a shared
2-to-32-second backoff. All SQL batches share a five-second timeout. Subscription
count is capped at 4096. The idle hub stops, and application shutdown closes it.

Existing event names/data formats remain intact. Task `Last-Event-ID` takes
precedence over `since`; revisions are current-state invalidations, not an event
replay log. Reconnects fetch current authorized data instead of replaying work.
Generation and notification responses capture their cursor before their data
reads; a concurrent later update is not acknowledged as already read. Task lists
retain their repeatable-read snapshot, and content already reads revision first.

## Client

`live-events.js` owns reconnect lifecycle for generation, notifications and
admin content, with capped jittered exponential backoff and stale-source guards.
Tasks retain their existing countdown/backoff/visibility controller. A `ready`
event reconciles current data even if the revision number appears unchanged.
Generation and notifications retain the last successfully applied read cursor,
not the last SSE announcement; a lower current revision after restore is valid.
Generation read bursts are coalesced into one pending refresh. Content keeps its
existing keyed DOM reconciliation, reveal state, dialog and scroll anchoring.

Hidden generation pages close their optional job SSE, slow queue polling from
5 to 30 seconds, and history/jobs from 30 to 120 seconds. Hidden admin content
pauses live reads and ignores late responses. Notification SSE remains active
for permitted browser notices; its optional read timer slows to 120 seconds.
Page departure stops these controllers/timers, and bfcache return resumes them.
These are read-only lifecycle changes, not changes to durable operation recovery.
The optional admin-system overview also slows from 10 to 60 seconds while hidden,
discards departed/superseded reads, and stops after an access failure.

## Isolated SQL Measurement

The test uses real HTTP streams and the disposable PostgreSQL, with four streams
per synthetic tab. `TestLiveLegacyPollingDatabaseBaseline` replays the pre-F12
SQL paths, including the task permission query. It is a test-only reproduction,
not a claim that the old production binary was executed. Both measurements scale
the former 750 ms cadence to 100 ms; the task baseline preserves its 2s/750ms
ratio. Each steady window is 550 ms after all initial responses arrive. Initial
authentication middleware/TouchSession and browser list requests are excluded.

| Synthetic Tabs | SSE Connections | Previous Paths | Shared Hub |
| --- | --- | --- | --- |
| 1 | 4 | 19 SQL calls | 5 SQL calls |
| 10 | 40 | 190 SQL calls | 5 SQL calls |
| 50 | 200 | 962 SQL calls | 5 SQL calls |

Counts are observed results, not exact future timing guarantees. The HTTP
connections, application data fetches and memory still grow with tabs; only
shared revision/auth polling is independent of duplicate subscriptions. More
than 256 distinct active sessions requires more batches. CPU, production p95
latency and real-user workloads were not measured by this test.
Two final race-instrumented repetitions again observed 5/5/5 hub SQL calls;
the legacy path measured 19/190/1022 and 19/190/950 respectively. The difference
in the 50-tab baseline is timer alignment/startup spread, not a fixed contract.

## Verification

Addressed Go/PostgreSQL tests passed: batching, owner/session binding, explicit
session expiry/idle/account expiry/disable/revocation, unchanged idle timestamp,
all-topic permission loss, recovery, bounded subscribers, coalescing, shutdown,
concurrent registration, idle restart and shared database-failure backoff. A real
PostgreSQL table lock pauses the generation list read while its owner revision
advances and confirms the older returned cursor cannot swallow that update.

Final verification:

- Full Go/PostgreSQL test suite passed after the owner-revision/read-order
  refinement: database 32.335 s, Gateway 139.874 s, Store 43.274 s, updateagent
  4.309 s. The image includes Python and FFmpeg; real guard tests were enabled.
- Addressed Gateway `-race -count 2` passed in 28.184 s, including real HTTP/SQL,
  both load measurements, session/scope changes and concurrent list invalidation.
- All 206 JavaScript unit/contract tests passed after the final client changes.
- Chromium 32 tests passed at 390/768/1440/1920; Firefox 16 and WebKit 16 passed
  at 390/1440. These include existing two-tab notification deduplication,
  source-target navigation, a11y checks and session loss. New checks cover burst
  coalescing, lower revisions, ready reconciliation, hidden polling, unchanged
  DOM identity, reconnect cursors and system-overview access loss.
- Existing all-route light/dark checks plus keyed content updates and keyboard
  studio/library behavior: 6 passed, 2 intentionally desktop-only skips. No
  screenshot baseline was changed. Final mobile/desktop renders were reviewed.
- Full `go vet ./...`, Windows amd64 `CGO_ENABLED=0 go build ./...` and
  `git diff --check` passed. Cross-built programs were not installed or run.

The temporary database was verified as network `none`, no ports or mounts,
tmpfs-only data, then removed. The separate preview remains bound only to
`http://127.0.0.1:18112/preview/generate`. Other previews, production, installed
agents, ComfyUI, GPU/mining and real configuration were not modified.
