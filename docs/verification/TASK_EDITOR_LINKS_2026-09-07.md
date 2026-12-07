# F07/D06: task-to-editor navigation

Implemented locally. Production was not migrated, restarted or deployed.

## Contract

Owner-scoped task details now provide a labelled editor action when its source is
still available:

- A caption opens its working dataset and exact image/asset pair. The server
  verifies current membership in the decrypted manifest. The editor verifies
  the pair again after loading, since the dataset can change between requests.
- A caption series opens its recorded working dataset without selecting an
  arbitrary frame. Historical membership and aggregate counts remain unchanged.
- A training job opens its own immutable dataset snapshot, not the newest working
  copy. Opening is read-only. The existing explicit Restore Copy action creates
  a separate working dataset; it neither overwrites another set nor starts a job.

Missing or foreign sources do not produce a usable editor link. A removed or
replaced frame has an explicit explanation. Deleting a working dataset deletes
its individual caption jobs under the existing retention contract, but its series
summary and training snapshot can remain available. No new lifecycle or cleanup
rule is introduced by this change.

Editor query parameters select either one version or one dataset, optionally with
both an image and asset ID. Duplicated, mixed, empty and malformed selectors are
rejected. An explicit failed dataset load never falls back to the newest set.
Retry retains the exact ID and requested frame. Choosing a different saved set or
creating a new one after a failed initial load is an explicit recovery action.

The current dataset address follows save/create, switch, restore, fork and delete.
Reload preserves the linked frame after an exact match; missing-frame recovery
keeps the dataset but removes the invalid selection. Load epochs prevent a late
response or error from replacing a newer selection, restored copy or new draft.
Returning during an unfinished page load resumes the retained dataset/frame target
instead of leaving the editor in a permanently disabled loading state.
Version/gallery dialogs similarly ignore replies from a closed or replaced view.
Dataset choices load independently of a requested version, so closing a slow
version request does not prevent switching to another working set.

The editor hydrates only new Lucide placeholders. Replacing an already rendered
SVG during an input blur was discarding the first pointer click on its button;
the create/delete navigation test exposed this and now checks the normal first
click with a real browser confirmation. No shared theme or icon library changed.

The source-version action is deliberately not called Resume or Repeat Training.
Full profile/tuner compatibility and reproduction of resolved training parameters
remain F08. A saved dataset snapshot alone is not proof of reproducible training.

## Evidence

- Three focused task-detail integration passes on a temporary PostgreSQL 16
  instance passed. Cases include exact source identity, changed/removed frames,
  malformed cross-owner associations, missing snapshots, working-set deletion,
  retained training source, existing retry settlement and stream permissions.
- Full Go regression with a temporary database passed on Go 1.26.6; `go vet ./...`
  passed without external networking. Node regression: 119 passed.
- Final Playwright 1.62.1 run: 125 passed, 42 deliberate viewport skips, one
  navigation failure before document load (`net::ERR_NO_BUFFER_SPACE`). That same
  unchanged dataset-reorder test then passed three times in fresh browsers.
  This provides passing evidence for all 126 exercised viewport/scenario cases,
  but is not described as a single clean full run. All 32 new editor-link cases
  passed in the full run. The gate includes the existing dataset, caption-panel,
  task and notification suites, both themes and 320/390/768/1440/1920 px.
- Axe checks found no serious/critical issues in the new theme cases. Desktop
  source-version/frame and narrow 320 px screenshots were visually inspected:
  controls remain visible, names wrap and source media renders without cropping.
  Artifacts: `artifacts/task-editor-links-acceptance/{report,test-results}` and
  `artifacts/task-editor-links-network-recheck/{report,test-results}`.
- The version retry/late-dialog and first-click delete tests passed three times
  after the icon fix. Source-version retry also clears its obsolete error banner.

The test database used tmpfs storage, no published ports, no production connection
and an internal-only Docker network. Its container and network were removed after
the final focused passes. Go source was mounted read-only for tests.
No real model, training, ComfyUI, mining or GPU operation is invoked.

Browser journeys use the isolated in-memory dataset preview and fixture task
responses containing matching editor links. The real task-detail handler and its
source ownership checks are covered separately by PostgreSQL integration tests.
The unfinished-load page lifecycle test dispatches persisted pagehide/pageshow
events to control ordering; it is not proof of every native back-forward-cache
policy. Real authentication expiry, Firefox/WebKit, legacy visual baselines,
usability and GPU/model acceptance remain outside this focused gate.

## Remaining

F07/D06 still require verified GPU-wait details, row thumbnails/nearest actions,
historical-series browsing/bulk actions, broader source/permission/browser
acceptance and rollout. F08 owns full training reproducibility; F12 owns shared
revision fanout and live session invalidation. The overall goal remains open.
