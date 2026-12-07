# Task Row Actions and Saved Generation Editing

Status: implemented and locally verified. Local verification
only, not production rollout or complete F07/D06 acceptance.

## Scope

The existing task list now has one independent, labelled 44px icon button per
source row. Selecting the row still opens its inspector. The next step is a
server-generated hint from the existing owner-scoped page snapshot, not an
authorization grant or a new source state machine.

- Cancellable generation, training and caption tasks offer cancellation.
  Pending cancellation offers inspection instead; postprocessing/archiving
  do not acquire cancellation that the source does not support.
- Terminal generations with saved input offer parameter editing. Completed
  work says "Use parameters"; failed work offers editing and repeating.
- Completed training with a recorded artifact offers its existing download.
  Other terminal training with a retained version opens that exact version.
- Retained caption sources open the exact dataset/frame editor. There is no
  automatic caption retry or training launch from the row.
- Missing sources, unknown states and unsupported actions fall back to
  inspection. Batch grouping and its existing inspector actions are unchanged.

Every actionable click reloads the selected source detail before proceeding.
Cancellation still uses the existing confirmation and CSRF/owner/state checks.
A stale hint cannot submit cancellation, navigate to missing parameters or
download a missing artifact. Closing/changing selection invalidates the pending
intent; a late response cannot reopen confirmation. Connection/access failures
retain the existing mutation-disable and private-content invalidation contract.

## Generation Editing

`/generate?edit_job=...` reads saved values through the existing owner-scoped,
CSRF-protected `/generate/jobs/retry` handler. Its response is private/no-store.
This read never submits a generation. Plain `?job=` remains history selection.

The controller checks the exact source ID and required string-valued fields.
The studio validates scenario/workflow/model compatibility before replacing
the form. Missing or incompatible input blocks launch until an explicit retry
or decision to keep the current form. It does not select a default workflow
silently. Source file references must be selected again when required.

Late source data cannot overwrite trusted user edits without a second choice.
Keeping current values aborts the read; hidden/pagehide reads pause and resume
the same source. Consuming the source removes its query parameter so reload
restores the user's saved draft rather than re-importing the original values.
Batch and assistant execution are disabled on import. The original parent ID
is retained in the encrypted draft and restored for an explicit later launch;
this stored value does not bypass the existing launch-time ownership checks.

Return links are restricted to same-origin task routes and preserve list
filters/selection. When a banner action disappears, focus moves to a usable
control instead of remaining on a hidden button.

## Verification

- Full `go test -p 1 ./... -count=1 -timeout=300s`: passed, with an isolated
  PostgreSQL 16 Alpine container, no network/published ports and tmpfs data.
  The container was removed after testing. Sources were mounted read-only;
  offline module/build caches were used, with no GPU devices.
- `go vet ./...`: passed. JS: 138 tests passed, including source controller,
  known-action normalization and existing frontend contracts.
- Go tests cover source/artifact availability and ownership, state-to-action
  mapping, private projection fields, owner detail links and encrypted draft
  lineage round-trip. Existing source mutation handlers remain authoritative.
- Focused Chromium UI: 50 passed, 4 deliberate matrix skips, zero failures.
  This includes exact caption frame and immutable training version navigation,
  cancellation confirmation, stale hints, revoked access, missing artifacts,
  parameter conflict/retry, draft reload and captured explicit-launch lineage.
- The initial reload test hit the preview's deliberately unavailable preflight.
  The test now intercepts preflight and launch, as existing dispatch tests do;
  no production validation was weakened and no real generation was submitted.
- Final broad Chromium matrix: 146 passed, 6 deliberate matrix skips, zero
  failures. It includes tasks, previews, row
  actions, source editing, existing studio modes and durable dispatch at
  390/768/1440/1920px, plus a 320px action/confirmation check in both themes.
- Screenshots inspected: desktop light and mobile dark task rows, mobile light
  parameter conflict and desktop dark imported parameters. No overlap observed.
  The audited row/source cases have no serious or critical axe violations.
- The 320px test passed again after scrolling to the row before its screenshot
  and adding confirmation screenshots. Both themes and focus restoration pass.
  The light row and dark confirmation screenshots were visually inspected.
- `git diff --check`: passed.
- The [series-history follow-up](TASK_SERIES_HISTORY_2026-09-07.md) ran all row
  action and saved-source tests in Firefox and WebKit at 390/1440px, including
  both-theme layouts and the extra 320px action check. Both engines passed.
  The download test now verifies an actual HTTP attachment, its filename and
  bytes; explicit repeats also passed in Chromium and Firefox. The intercepted
  attachment had failed to produce WebKit's download event. Production download
  behavior did not need to change.

Artifacts: `artifacts/task-actions-focused-final/`,
`artifacts/task-actions-ui-final/` and `artifacts/task-actions-320-final/`.
Browser routes intercept state changes and
use fixed media fixtures; these checks do not prove live GPU execution.

## Remaining Work

F07/D06 and the product plan remain open: queue presentation in the list,
training covers/video posters, optimized thumbnail
bytes, broader browser/usability acceptance, large datasets and rollout.
The new source-editing flow now has Firefox/WebKit evidence in the follow-up;
this is not browser acceptance for the entire application. Only the local fixture preview was
restarted. Production Gateway, ComfyUI, Ollama, OpenWebUI and mining were not
changed, stopped or invoked for GPU work.
