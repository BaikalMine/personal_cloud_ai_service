# Caption Series History

Status: implemented and locally verified in Chromium, Firefox and WebKit.
This is local F07/D06 progress, not production rollout or overall acceptance.

## User Journey

Tasks > Captions > Series lists explicitly recorded caption series. Frames
remains the ordinary caption-job view. The default/all list and active counts
continue to count source jobs, not their overlapping series aggregates.

Series can be searched by their recorded name or ID, filtered by state including
partial completion, and bounded by local dates. A row shows completed/total and
nonzero failed, cancelled or unavailable counts. It does not display a synthetic
percentage, thumbnail or shared GPU position. Existing list pagination, refresh,
connection recovery, inspector and keyboard actions apply.

Opening a retained series shows its exact recorded attempts and outcomes. A
missing or superseded attempt remains unavailable instead of opening a newer
description. Opening a currently available member preserves a return to the
browsed series, even when the member's ordinary link points to another, later
series. This return context and list filters survive reload. It is a navigation
hint, never an authorization grant; source details remain owner-scoped.

The selected working dataset can have been renamed or deleted. Its current
name does not replace the historical name or change search results. Deleting
the dataset does not itself delete retained series. Existing retention/pruning
rules remain authoritative; this is not indefinite history and cannot recreate
series that were never recorded.

## Implementation

- `ListTasks` accepts `kind=lora_caption_series`. Its explicit series branch is
  excluded from the default source-job union. It independently checks owner and
  training permission and reads stored counters without decrypting job payloads
  or issuing per-member/detail requests.
- Revision, total, page and summaries share the existing read-only repeatable
  read transaction. Ordering is immutable `(created_at, kind, id)`; the cursor
  binding includes owner, permissions, kind, state, text and dates. An update
  cannot move an old series across a creation-order page boundary.
- The API extension is additive to schema version 1. Series detail links use
  the existing owner-scoped endpoint and offer inspection, never automatic
  retry/cancellation/training. No migration or new background worker is needed.
- The existing task revision already tracks series updates/deletions. GPU
  monitoring continues to exclude aggregates. Retained counts are separate
  from source availability, and source handlers recheck access when opened.
- The caption view selector reuses the shared native field and state control.
  Unsupported series states are hidden and reset when switching view. A revoked
  family returns to accessible filters. Late reads cannot replace another view.
- `PLAYWRIGHT_BROWSER` now selects Chromium (default), Firefox or WebKit in the
  existing test config. Chromium baselines retain their paths; other engines
  use separate directories. No screenshot baselines were regenerated.

## Evidence

- Addressed store/API checks passed three times against PostgreSQL 16 Alpine:
  owner and permission separation, three same-timestamp pages, cursor binding,
  partial/literal/date filters, immutable names, source deletion, revision
  changes and mutation-free reads. The API verifies the summary/link envelope.
- Full `go test -p 1 ./... -count=1 -timeout=300s` and `go vet ./...`: passed.
  The temporary database used no network, no published ports and tmpfs storage;
  it was removed after testing. Source mounts were read-only and caches offline.
- JS: 140 tests passed, including summary validation and typed series identity.
- Broad Chromium regression: 175 passed, 21 deliberate matrix skips, zero
  failures, across 390/768/1440/1920px. It includes source editing, row actions,
  exact editor links, notifications, series and existing task behavior.
- The broad run preceded a layout-only adjustment placing the caption view
  beside task types where space permits. Final series/layout matrix: 25 passed,
  3 deliberate skips, zero failures; repeated after the label-selector change
  with the same result. Both themes and the additional 320px case passed.
- Firefox and WebKit each passed 42 checks with 2 deliberate skips, zero
  failures, at 390/1440px. The suites include series, row actions and source
  editing, both-theme layout cases and an additional 320px check.
- WebKit initially did not report a download for the intercepted attachment
  response. The preview now serves a real HTTP attachment with fixture-only
  bytes. Download events, filename and content pass in all three engines, with
  explicit two-viewport repeats for Chromium and Firefox. No production
  download behavior was changed and this file is not a usable LoRA model.
- Production JavaScript delivery and embedded-template checks passed again
  after the layout adjustment. No new production asset path was introduced.
- `git diff --check`: passed.
- The preview contains 43 series to exercise a real second page. Its fixed
  historical members are explicitly unavailable, not replacements for old
  results. Browser network interception simulates failures and changed links;
  these tests never submit real GPU jobs or mutate production data.

During test development, invisible radio/text hit targeting differed across
engines. Tests now click the full label and assert that its native radio is
checked, without forced clicks. The no-fan-out counter was narrowed to series
details: the ordinary All view already loads a generation package summary.
Neither adjustment weakened source behavior or permissions.

Artifacts: `artifacts/task-series-chromium-final/` (broad regression),
`artifacts/task-series-label-final/` (final series layout),
`artifacts/task-series-firefox-final/`, `artifacts/task-series-webkit-verified/`,
and `artifacts/task-download-{chromium,firefox}-final/` (actual HTTP downloads).
Inspected screenshots include Chromium desktop/tablet light lists, 320px dark
historical detail, Firefox desktop dark list and mobile source conflict, and
WebKit 320px light detail. No overlaps observed. The audited list/source/row
layout cases have no serious or critical axe violations.

## Remaining Acceptance

The full plans remain open. F07/D06 still needs list-level GPU presentation,
training covers/video posters, optimized thumbnail bytes, larger-scale and
usability acceptance, and controlled rollout. This history view does not solve
the F12 shared event hub or many-tab load. Only the local fixture preview was
restarted; production Gateway, ComfyUI, Ollama, OpenWebUI, mining and real GPU
execution were not changed or invoked.
