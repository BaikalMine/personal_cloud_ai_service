# Four-Step LoRA Training Workspace: Local Acceptance

Date: 2026-09-07. D07 workspace implemented and checked locally. This is not
production deployment, real GPU acceptance, or completion of the overall plan.
Design: `LORA_TRAINING_WORKSPACE_DESIGN_2026-09-07.md`.

## Delivered Journey

- Material contains saved/new dataset identity, trigger, concept and images.
- Captions pairs a desktop thumbnail grid with one selected photo and caption;
  mobile uses the selected photo and frame strip. The inline/full-photo views
  share selection, trigger/body and manual revisions. Include/exclude, reorder,
  remove, quality recommendations, single description and series remain usable.
- Training contains the compatible profile/base, resolution, named preset with
  actual values, summary and explicit launch. Stage navigation and Enter outside
  this stage do not launch; validation reveals the first invalid hidden field.
- Result follows one exact run, survives reload without resubmission, links to
  its source version and library/passport, and retains cancel/download behavior.
  Hidden pages pause polling, terminal runs stop it, and network failure does not
  fabricate a failed run. Failed-run retention is visible.

The existing controller still owns autosave, uploads, immutable versions, ZIP,
conflicts and caption jobs. Stage changes preserve enabled form values. Explicit
new/switch/restore/delete clears the old run; autosave does not. A new empty set
remains empty on reload instead of being replaced by a different saved set.
Historical LoRAs remain in the library rather than below the training form.

## Evidence

| Check | Final result | Evidence |
| --- | --- | --- |
| Full Go with isolated PostgreSQL | Passed, uncached, all packages | `go test -p 1 -count=1 ./...`, `TEST_DATABASE_URL` points only to temporary test DB |
| Focused server workspace tests | Passed | `go test ./internal/gateway -run LoraWorkspace -count=1` |
| Static Go checks | Passed | Final `go vet ./...` |
| JS state/controller tests | 155 passed | `node --test internal/gateway/testdata/js/*.test.cjs`, network disabled |
| Chromium affected regressions | 116 passed, 48 expected skips, 0 failures | `artifacts/lora-workspace-chromium-final/report/index.html` |
| Firefox stages and caption panel | 45 passed, 3 expected skips, 0 failures | `artifacts/lora-workspace-firefox/report/index.html` |
| WebKit stages, captions and engine smoke | 47 passed, 9 expected skips, 0 failures | `artifacts/lora-workspace-webkit/report/index.html` |
| LoRA gateway snapshots, no update | 7 passed, 9 expected skips, 0 failures | `artifacts/lora-workspace-gateway-final/report/index.html` |

Chromium regression files: `lora-workspace`, `lora-datasets`,
`lora-caption-panel`, `lora-quality`, `task-editor-links` under `tests/ui/`.
Firefox runs workspace and caption files. The WebKit run also includes
`assistant-browsers.spec.cjs`, which explicitly launches both Firefox and WebKit
for generation Apply/focus and full-photo caption save/focus checks.
Skips are declared desktop-only or duplicate-width cases, not suppressed failures.

New browser scenarios cover stage transitions, reload, hidden identity validation,
one explicit launch, exact result selection, shared manual caption revisions,
connection loss, queued/completed/failed/cancelled results and long names.
Retained regressions cover 100 frames, ZIP, versions, two-tab conflicts, late
assistant replies, caption cancellation/retry/reconnect and exact task links.
The PostgreSQL test verifies foreign ownership (404), invalid CSRF (403), no
mutation on rejection, workspace/library cancel redirects and hostile return
values. It makes no ComfyUI submission.

## Visual Verification

- Both themes at 390/768/1440/1920 CSS px, plus 320/1280 and equivalent 200%
  reflow geometry (640x450 CSS viewport with device scale factor 2).
- This is not a claim of manually setting the browser toolbar to 200% zoom.
- Screenshot inspection included desktop Material and selected-photo Captions,
  mobile Material/Captions and failed Result, as well as previous modal and
  extra-width captures. Photos retain their actual aspect ratio and use contain.
- Control bounds, horizontal overflow, focus restoration and serious/critical
  accessibility assertions in the affected suites passed. No blanket WCAG
  certification is implied.
- Four user training snapshots changed intentionally; administrative snapshots
  did not. The final snapshot run passed without updating expectations again.
- Fixed mobile navigation appears partway down full-page captures because it is
  anchored to the viewport. Interactive bounds/reflow checks cover scroll access.

## Limitations and Cleanup

`scripts/test-unit.sh` stopped at its formatting gate on CRLF files already
unchanged in the worktree (approximately 150 files). No unrelated line-ending
rewrite was performed. Full Go tests and vet were run directly and passed; the
shell wrapper itself must not be reported as passing.

The temporary `gateway-lora-workspace-db-20260907` container and
`gateway-lora-workspace-test-net-20260907` network were removed after acceptance.
The pre-existing module cache was retained. The read-only-source preview
`gateway-lora-workspace-preview-20260907` remains on loopback port 18093:
`http://127.0.0.1:18093/preview/lora-training`.

Production Gateway, production PostgreSQL, ComfyUI, GPU execution and mining
were not modified or exercised. Preview training/caption responses are fixtures;
they demonstrate UI behavior, not training quality. Full user acceptance,
real model-quality evaluation, coordinated release and other roadmap/redesign
items remain open.
