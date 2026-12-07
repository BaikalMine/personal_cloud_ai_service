# F07/D06: task workspace and source details

Status: implemented and locally verified slice, not complete F07/D06 acceptance
or a production rollout. This extends the earlier
[read model](TASK_READ_MODEL_2026-09-06.md).

## Delivered

- Authenticated `/tasks`, wired into permission-filtered desktop/mobile navigation.
  Go templates, shared controls, Lucide and existing theme tokens remain in use.
- All/generation/training/caption filters, state, literal search and inclusive
  local-date UI boundaries; 40-row keyset continuation through the existing API.
- Stable source IDs, grouped generation packages, full package details and only
  matching children in filtered lists. Selection, loaded-page count, expansion
  and scroll persist within a tab. New revisions reconcile rather than duplicate.
- Owner-scoped `GET /api/tasks/detail` supplies generation, training, caption and
  batch details. Even administrators cannot request another owner's task here.
  Source ciphertext and executor credentials remain absent from JSON responses.
- Generation media and studio link; LoRA metadata and permitted download; caption
  preview/text/copy and retry. Source-validated cancellation uses existing POST
  endpoints with CSRF and a confirmation dialog. Training cancellation can return
  JSON to this UI while its existing form redirect behavior remains available.
- Caption retry is withheld for an unsettled prior inference; malformed encrypted
  caption input fails closed. There is no new model dispatcher in this UI.
- Sticky desktop inspector keeps footer actions visible; below 1000 px a native
  full-screen modal contains focus. Media uses contain sizing. Long text wraps.
- SSE revision updates, hidden-page pause/resume, backoff/countdown and manual
  reconnect; disconnected UI retains confirmed source states and disables writes.
  Expired-login refresh removes the list and closes/clears the inspector. Partial
  source-access revocation closes the stream and restores an accessible filter.
- Generation studio can fetch an explicitly selected job outside its latest-60
  history page. This does not extend source retention or invent a missing job.

The read-only preview at `http://127.0.0.1:18088/preview/tasks` uses fixed fixtures
and an attributed corpus photograph. It never connects to the production DB,
queue, model or GPU. Browser mutation tests intercept POST responses; clicking
preview actions is not proof of real source execution.

## Verification

Final Go checks used `golang:1.26.6-alpine`, read-only source, offline module/build
caches and no GPU devices. Integration tests shared the network namespace of a
dedicated PostgreSQL 16 Alpine container with `--network none`, no published ports
and tmpfs data. That database was removed after the run.

- Addressed task/detail/navigation tests passed with PostgreSQL. New cases cover
  HTTP/query validation, all source detail identities, administrator owner scope,
  absent source rights, package child identity, caption decryption failure,
  unsettled/completed inference retry capability, and an actual streaming HTTP
  response closing after a partial permission revoke.
- `go test -p 1 ./... -count=1 -timeout=300s` with that PostgreSQL: passed.
- `go vet ./...` without external networking: passed.
- `node --test "internal/gateway/testdata/js/*.test.cjs"`: 115 passed. Five new
  task-model tests cover typed IDs, merge/order, cancellation display, grouping
  and local-date validation. These are not a substitute for browser checks.
- Pinned Playwright 1.62.1 container, `tasks.spec.cjs` and `shell.spec.cjs`:
  63 passed, 9 deliberate matrix skips, zero failures. Of these, 41 executed
  task checks cover 390/768/1440/1920 widths, both themes, filtering/empty/date
  errors, batch selection/reload, filtered children, source-targeted confirmed
  cancellation, caption retry CSRF, offline recovery, expired login, 45-row
  pagination with a changed revision and reload, late details, revoked family,
  and an extra 320px long-name/prompt layout.
- Inspector footer bounds and no horizontal viewport overflow are asserted.
  Real image loading is asserted. Axe found no serious/critical violations in
  the selected inspector/theme cases and the shell's audited surfaces.
- Screenshots were rendered in both themes at four widths and for the 320px
  long-text case. Desktop action clipping found by visual inspection was fixed
  before the final run. Final desktop, tablet and mobile examples were inspected.

Artifacts: `artifacts/tasks-ui/report/index.html` and
`artifacts/tasks-ui/test-results/`. The focused suite writes inspection images;
it does not update or certify all existing screenshot baselines. The full legacy
visual regression suite was not rerun in this slice. `git diff --check` passed.

## Remaining Acceptance

F07/D06 remain open. Required work includes unified training/caption-series
notifications and deduplication, durable caption-series identity, verified GPU
wait position/reason, complete editor/retry deep links for training/captions,
comprehensive row thumbnails/nearest actions, and broader real-data acceptance.
The bell still uses the existing generation notification system, not the new
task read model. The preview's downloadable LoRA is only a fixture URL.

The new SSE handler currently polls per connection. Shared-hub fanout, 1/10/50-tab
load evidence and live session-expiry invalidation belong to outstanding F12;
user/account permission checking is not proof of session invalidation. Large
datasets beyond the 45-row browser fixture, Firefox/WebKit, video playback
restoration, full baseline regression and user usability acceptance remain open.

No production Gateway, ComfyUI, Ollama, OpenWebUI, mining process or real GPU job
was changed or invoked. F04 real-GPU acceptance, F06 independent review/baseline,
deployment and the full roadmap/redesign goal are not satisfied by this slice.
