# Administrative LoRA Training Workspace

Date: 2026-09-13. Scope: the administrative training surface in D09.
Status: implemented and verified locally. Not deployed. The overall product
roadmap, remaining D09 surfaces, D10 and real GPU acceptance remain open.

## Implemented

- Replaced the last-200 history window with a server-filtered 25-row page over
  all retained training jobs. Search covers retained owner names, job names,
  output names, profiles, base models, exact public IDs and owner IDs. Percent
  and underscore remain literal search characters, not SQL wildcards.
- State/family filters, attention/newest/oldest/artifact ordering, page clamping
  and summary totals are server-owned. Count, filtered aggregates and rows share
  one read-only repeatable-read transaction. No schema migration was added.
- The main list shows owner, retained deleted-owner identity, actual source
  state, meaningful active progress, profile, artifact size and allowed actions.
  Sizes are agent-reported metadata, not a fresh filesystem measurement. A
  missing size is not presented as a verified zero-byte file.
- Parameters, complete diagnostics, IDs, model and artifact filenames remain
  available in disclosures. Agent profiles are secondary to active jobs.
  Mobile filters collapse on entry; the native form remains open without JS.
- Cancel/download/delete still use the existing handlers and their current-state,
  admin and CSRF checks. Cancellation already requested is distinguished from a
  new available cancellation. Redirects retain only the allowlisted filter/page
  context on a fixed administrative path. Create opens the existing new editor,
  not the LoRA library.

## Read Ownership And Safety

`admin_lora_training.go` owns the administrative view and the GET overview/GPU
routes. The JSON overview contains an escaped template fragment, not serialized
domain jobs. Dataset paths, dispatch tokens and agent job IDs are not exposed.

`AdminTrainingGPUSnapshots` explicitly adapts training IDs to the existing shared
GPU projection. Public task scope is not broadened: generation/caption sources
and the public owner filter remain unchanged. The HTTP adapter rejects other
kinds, duplicate or malformed identities and oversized batches. Reads do not
acquire/renew/release work or probe an executor.

`admin-training.js` owns the single list refresh, coalescing reads, timeout,
backoff, hidden/pagehide pause, bfcache resume and access-loss clearing. Normal
list polling is 30 seconds with error backoff up to 120 seconds. The existing
`task-gpu.js` list monitor independently owns GPU freshness and positions, using
its 5-second interval and 10-second monotonic maximum age. Source rows, profile
checks and GPU observations are not claimed to be one atomic snapshot. Without
JS, no live GPU position is claimed.

Focused rows and native confirmations defer fragment replacement, including a
read already in flight. The original form/submitter survives until confirmation
ends. Only the accepted native POST suspends reads; no mutation is replayed.
Expanded details and independently owned GPU nodes survive list replacement.
Access loss clears rows and private confirmation text, closes the dialog and
provides a focused sign-in link. No second confirmation owner was introduced.

The old page-only CSS block was removed from style.css. admin-training.css owns
layout while retaining shared tokens, controls, badges and focus states. Both
new assets are present in the actual routing/version inventory.

## Verification

| Check | Result |
| --- | --- |
| Targeted store/gateway race with isolated PostgreSQL, count 2 | Passed |
| Full gateway/store packages with isolated PostgreSQL and race | Passed; gateway 167.143s, store 49.381s |
| Full Go race, all packages | Passed; this separate run had no live PostgreSQL |
| Full JavaScript suite | 392 passed, 0 failed |
| go vet, all packages | Passed, including final rerun |
| Windows build, all packages | Passed; gateway/ui-preview repeated after final CSS |
| gofmt -l and git diff --check | Passed |
| Final Chromium, new page and adjacent regression | 42 passed, 6 intentional existing duplicate skips |
| Final Firefox, complete new-page suite | 36 passed, 0 skipped |
| Final WebKit, complete new-page suite | 36 passed, 0 skipped |

SQL evidence includes 213 jobs, every page with no omissions/duplicates, filtered
aggregates, literal search, deleted owners, sorting, empty results and clamping.
GPU evidence includes cross-owner administrative training reads, unchanged public
owner/permission isolation, absent/deleted sources and expired ownership that
remains unconfirmed instead of becoming free. An HTTP test exercises the actual
admin router, JSON fragment, denied CSRF mutation and GPU response. Escaping and
private-field non-disclosure have separate template checks.

Browser checks cover both themes at 390/768/1440/1920, plus 320/640/1280 long-text
layouts, keyboard details, profile disclosures, filtering/pagination/reload,
new-editor navigation, cancellation and deletion confirmation, download transport,
in-flight confirmation races, access loss, offline data retention and removal of
unconfirmed queue positions. Native forms are checked with JavaScript disabled.
No serious/critical axe violations were found in the checked main surface.

Eight new theme baselines and four previous administrative training baselines
were intentionally updated. Final Chromium ran with read-only snapshots. The
existing user-training, Operations and AI-content checks remained unchanged.
Artifacts: `artifacts/admin-training-ui/`, especially `chromium-verified`,
`firefox-verified`, `webkit-verified` and `baseline-buttons`.

## Corrections Found During Verification

- The preview originally inherited a public-base link outside its own server;
  it now overrides that base locally. The editor legitimately adds its material
  step to the URL; the navigation assertion now checks the actual route contract.
- Initial mobile filters pushed the active list too far down and clipped a
  selected label. Mobile disclosure and shorter finite-option labels fixed this.
- WebKit displayed the preview's text artifact rather than downloading it.
  Its fixture now uses application/octet-stream, matching the existing real
  handler; the targeted repeat and full final WebKit suite passed.
- A visual inspection found a wrapped final letter in a tablet download button
  after fragment refresh. Stable 18px icons, bounded gaps/padding and nowrap
  fixed it; all browser suites now assert single-line action text.
- The early screenshot run lacked new baselines in the read-only mount. This
  was not counted as a passing run; baselines were created after visual review
  and then verified without write access.

## Boundaries And Cleanup

The preview supplies controlled profiles/jobs/GPU observations and a harmless
download fixture, not a trained safetensors artifact. No real model training,
GPU launch, agent installation, production cancellation/deletion or deployment
was performed. The actual download handler was preserved, not certified anew
against a live training agent.

All checks have terminated. The isolated PostgreSQL fixture used tmpfs and was
removed after its ID, test label and data mount were revalidated. Test containers
used --rm and existing cached images; no new image or volume was created. The
existing UI preview remains intentionally available on 127.0.0.1:18095. Working
Gateway, moderator, PostgreSQL and OpenWebUI remained healthy; proxies running.
Docker VHDX compaction still requires permission for Docker/WSL downtime and is
not implied by this cleanup or previous TRIM.
