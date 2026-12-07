# Installed Login Theme, Delayed-Asset Video Check

15 September 2026, completed at 14:33 Moscow time. This is a scoped D01
observation of the installed public login, not full D01/D10 acceptance.

## Scope

The upstream was the installed Gateway `v2026.09.15-ready.1` at
`http://127.0.0.1:8090/login`. A loopback GET-only proxy preserved the upstream
CSP and delayed theme JavaScript by 900 ms, CSS by 300 ms and fonts by 1200 ms.
This models delayed assets, not a complete bandwidth/packet-loss simulation.
No authentication, production mutation, GPU request or Docker build was used.

Each native Windows browser engine covered 16 cases: 390x844 and 1440x900,
with dark/light cookies against the opposite OS preference, both system
preferences, dark/light localStorage without a theme cookie, and both explicit
cookie themes with JavaScript disabled. Automatic video was recorded through
load plus 500 ms. No screenshot call or page-style injection was used.

## Results

| Engine | Cases passing strict RGB check | Decoded frames | Content frames | Browser errors | Maximum channel deviation |
| --- | --- | --- | --- | --- | --- |
| WebKit | 16/16 | 933 | 503 | 0 | 3 |
| Firefox | 16/16 | 1108 | 726 | 0 | 4 |
| Chromium | 9/16 | 830 | 788 | 0 | 5 |

All 48 navigations returned HTTP 200. Across 2,017 identified content frames,
none of the three sampled canvas points was closer to the opposite theme than
to the requested one. This is not a claim that the strict matrix passed.
The four-channel-level threshold still fails 44 Chromium frames across seven
dark-theme cases. The observed exceptional sample was neutral RGB (24,24,24),
versus the intended dark (23,25,29); it was not a light-theme canvas. The
threshold was not widened, and these failures remain in the original results.
Video encoding is a possible explanation, not a proven root cause.

Visual inspection of a failing Chromium desktop frame confirmed a readable
dark login with the correct controls. Firefox's first content frames showed
correctly themed form controls while text was still waiting for delayed fonts.
That font-loading behavior is not accepted as a complete loading-state review.

## Analyzer Corrections

Firefox initially failed all 16 cases because blank startup padding and its
bottom browser status overlay were classified as application content. Actual
frames were inspected. The first correction removed horizontal startup bands
and the bottom 32 pixels of Firefox browser chrome; eight desktop cases still
failed on their first frame, which contained padding on both axes.

Analyzer version 3 counts pixels that differ from both their row's left edge
and their column's top edge. This distinguishes the central login controls
from uniform startup padding. The Firefox-only bottom 32-pixel exclusion is
also applied to the lower canvas sample. Synthetic self-checks distinguish
uniform startup, one/two-axis padding and browser status chrome from central
content, and still reject genuine content on the wrong theme background.

Both earlier Firefox analyses and the original videos were retained. WebKit
was reanalyzed from the same videos with version 3. Chromium was captured and
analyzed with version 3. No browser errors were filtered, no failing capture
was retried and no production CSS or JavaScript was changed.

## Artifacts And Limits

Under `artifacts/theme-matrix-20260915/`:

- `first-paint.cjs` and the GET-only `layout-probe.cjs` proxy.
- `first-paint-live-webkit/analysis-v3.json` and its original `results.json`.
- `first-paint-live-firefox/analysis-v3.json`, `analysis-v2.json` and original results.
- `first-paint-live-chromium/results.json`, including all seven strict failures.
- All 48 WebM recordings, first-content PNGs and failing-frame PNGs.

Uniform blank canvases are deliberately not classified as login content.
The test therefore cannot rule out a blank-canvas flash before controls appear,
or an event shorter than the captured video frames. Only three unobstructed
canvas points are checked per content frame; the full page, authenticated
routes, real devices, keyboard/zoom, role/state matrix and user tasks remain
outside this check. Chromium's strict RGB discrepancy also remains unresolved.
Full D01 and D10 must remain open.

## Runtime Readback

At 14:28 the installed Gateway container/image/version were unchanged and
healthy. Health, readiness, both login entry points and ComfyUI returned 200.
At 14:30 ComfyUI was still PID 4152, started on 13 September at 18:54:47.

Docker storage changed independently during these native browser checks:
OpenWebUI now runs image `ghcr.io/open-webui/open-webui:v0.11.3`, with container
start time 14:22:37; the previous v0.11.1 image is retained. VHDX was
48,658,120,704 bytes (45.32 GiB), compared with 39.32 GiB after the release.
The remaining reduction from the pre-maintenance 54,268,002,304 bytes is
5.22 GiB. There are 15 images and 8 volumes. The timing and new image suggest
the separate OpenWebUI update contributed, but do not attribute every byte of
growth. No additional cleanup, restart or compaction was performed in this
block, and the new/rollback images and all persistent data were left alone.
