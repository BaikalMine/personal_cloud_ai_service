# AI Content Workspace Verification

Date: 2026-09-13. Scope: the AI Content surface in D09, implemented in the
real Gateway template and static assets. This is local verification, not a
production deployment or completion of all D09/D10/F14 requirements.

## Delivered

- Replaced the large gallery/intro with unframed, scannable task rows: actual
  media, service, state, model, owner and creation time. Prompts and assistant
  lineage remain inside the inspector. Existing server task grouping is intact.
- Search submits the existing user/service/q contract; the existing Ollama
  filter is now selectable. Labels explicitly refer to recent tasks, not an
  unbounded history search. Retention statistics are a native disclosure.
- The inspector separates result, prompt, stages and technical data into
  keyboard-operable tabs. Original media stays contained, with original-view
  and download links using the existing protected media endpoint.
- admin-content.js is the single page owner; the old app.js implementation
  was removed. admin-content.css owns the page geometry; former responsive
  rules were removed from style.css. Both files are registered in the actual
  Gateway asset routes/version inventory.
- Full snapshots update retention and counts alongside keyed task rows.
  Selection, focus, disclosure state, preformatted scroll offsets and unchanged
  media nodes survive updates. Changed media identity/classification does not
  inherit a previous reveal. Video playback is preserved only for the same
  visible, still-permitted node; leaving the tab/page pauses it.
- Reads coalesce revision bursts, abort after 25 seconds, back off and support
  explicit retry. Hidden/pagehide reads stop; bfcache recovery waits for an old
  read to settle. Access failure stops reads, closes the inspector, removes all
  private page content and exposes a focusable sign-in link.
- Existing automatic moderation, author deletion, retention, task grouping,
  protected media serving and write permissions were not changed.

## Verification

| Check | Result |
| --- | --- |
| New JS lifecycle tests | 8/8 passed |
| All JS tests | 386/386 passed |
| Gateway race after template correction | Passed |
| Final go test -race -p 1 -count 1 ./... | Passed without a live PostgreSQL database |
| go vet ./... | Passed |
| Windows/amd64 cross-build of ./... | Passed; not installed or executed |
| Chromium final content + legacy regressions + baselines | 43 passed, 9 intentional project-duplicate skips |
| Firefox full content flows at 390/1440 | 17 passed, 1 intentional skip |
| WebKit full content flows at 390/1440 | 17 passed, 1 intentional skip |
| Final Firefox geometry/themes/keyboard/axe at all four sizes | 8/8 passed |
| Final WebKit geometry/themes/keyboard/axe at all four sizes | 8/8 passed |
| git diff --check | Passed |

The full Go run does not claim SQL integration coverage: live PostgreSQL tests
are skipped without TEST_DATABASE_URL. No SQL/store/runtime behavior changed
in this step. Template tests separately verify the inspector-only placement of
prompt lineage, Ollama selection, all media items, expiry/errors and retention.

Browser sizes: 390x844, 768x1024, 1440x900, 1920x1080, both themes. Additional
320/640/1280 checks cover long values and inspector overflow; 640 is an enlarged
layout proxy, not a claim of native browser zoom. Tests cover genuine JPEG and
MP4 fixtures, video progress/playback, chat, assistant decisions, queued and
cancelled tasks, stale/malformed/empty responses, filtering, copy, focus return,
hidden reads, media identity and access loss. No real AI generation or GPU
quality acceptance was performed. The existing JavaScript-dependent inspector
has not been redesigned into a no-JavaScript detail route.

## Rendered Review

Reviewed mobile, tablet, desktop and wide list captures, result/photo/video
views and prompt/data inspectors. An actual tablet capture exposed an image
escaping its fixed-height grid track: fixed by pinning the contained image to
the preview bounds and adding a geometry assertion.

Five intentional Chromium baselines were reviewed and updated: ai-content.png
at four widths and ai-content-task-detail.png at 1440. The final gate passed
without writable baseline mounts or snapshot updates. No unrelated baseline
was updated.

Artifacts: artifacts/content-ui/ with chromium-initial, chromium-expanded,
firefox, webkit, baseline-review, inspector-review, baseline-update,
chromium-final, firefox-final and webkit-final output directories.

Early non-green runs are retained honestly: a nil Events template count was
fixed; an old generic error expectation was updated to the actual detailed
error state; the legacy inspector test was made explicit about which of two
opening buttons it clicks. Initial baseline failures reflect intentional
layout changes and are not reported as passing runs.

## Operational Boundary

The existing isolated preview container was reused, not duplicated. All test
containers use --rm, cached images and the existing shared build caches. No
images were built, production container was restarted, native ComfyUI process
was stopped, or application volume was deleted in this step.

Preview: http://127.0.0.1:18095/preview/content
Additional mixed-state fixture: /preview/content?scenario=mixed

Physical Docker VHDX compaction still awaits explicit permission for Docker/WSL
downtime. Prior cleanup is documented separately in
DOCKER_STORAGE_CLEANUP_2026-09-13.md.
