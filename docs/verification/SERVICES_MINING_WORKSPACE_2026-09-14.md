# Services and Mining Workspace

Date: 2026-09-14. Scope: the D09 ComfyUI/OpenWebUI service pages and the
administrative mining workspace. Implementation and the gates below are local;
this is not deployment, physical GPU acceptance or completion of D09/D10.

## Implementation

- The server owns one escaped resource projection and the admin-only, GET-only,
  no-store `/admin/resources/overview` endpoint. Reads never issue mining commands
  or trigger physical GPU probing. Existing native POST handlers and CSRF remain.
- Service pages show dependency check/success timestamps, 30-day activity,
  current WebSockets, four kinds of recorded GPU work and mining holds.
  A real all-zero analytics series produces the empty state.
- Mining shows per-profile state, check/start time and PIDs, explicit hold
  reasons, native start/stop/default/enable/disable/delete/update/create forms
  and the script captured at page open. Validation failures retain submitted
  fields without copying one profile's archive fields into another profile.
- An absent, expired or unknown executor observation is not a free physical GPU.
  Executor observations describe their checked sources, not all external GPU
  processes. Captured timestamps and the recorded-work scope stay visible.
- Any stale mining profile blocks start/update across profiles. A fresh running
  profile can still be stopped. Existing server action validation remains the
  authority; client button eligibility is not an execution permit.
- `admin-resources.js` owns one coalesced 30-second read with timeout/backoff,
  hidden-page suspension and fresh bfcache recovery. It preserves original
  forms and inputs, defers a response during native confirmation, never replays
  writes and freezes commands after a configuration-version change.
- Transient errors retain marked facts and fields. Access loss stops reads,
  clears private data and confirmation text, and focuses the login action.
- Layout belongs to `admin-resources.css`; obsolete service/miner layout rules
  were removed from `style.css`. Shared tokens, controls and user mining remain.

## Completed Gates

| Gate | Result |
| --- | --- |
| Targeted resources/mining/fenced-mining PostgreSQL tests, race, count 2 | Passed |
| Full `internal/gateway` and `internal/store` with real PostgreSQL, race | Passed, 165.672 s and 46.626 s |
| All Go packages, race, no database environment | Passed; database tests are covered separately above |
| All JavaScript unit tests | 398 passed, zero skipped/failed |
| Chromium, final read-only snapshot run | 40 passed |
| Firefox | 40 passed |
| WebKit | 40 passed |
| New Chromium screenshot baselines | 16, followed by a run without baseline writes |
| `go vet ./...`, Windows amd64 cross-build, gofmt | Passed |

The browser matrix covers both themes and 390/768/1440/1920 viewports, plus
320/640/1280 long-name/path checks. It verifies layout, serious/critical axe
violations, source states, no-JavaScript forms, retained field/form identity,
confirmation cancellation with zero writes, one accepted update POST, live
transitions, offline recovery, configuration changes and access loss.
Desktop mining and mobile service/mining images were visually inspected.
Browser artifacts are under `artifacts/admin-resources-ui/`, with final runs in
`chromium-readonly`, `firefox` and `webkit`.

Intermediate test failures were corrected before the final gates: CreateMiner
returns an ID; the HTTP fixture must initialize its own GPU observation instead
of depending on a previous test; observation validity must not exceed 30 seconds.
These are fixture corrections, not weakened production admission checks.

## Boundaries

The preview uses deterministic synthetic dependency/mining states. It does not
prove a real mining binary update, a real GPU pause/resume, external executor
coordination, or the remaining D09 pages. Windows verification here is a
cross-build, not a new native release gate. No application version was deployed.
The isolated test PostgreSQL used tmpfs and was removed after every required
test process finished. No test image or volume was created for this pair.
Docker storage maintenance is recorded separately in the maintenance protocol.
