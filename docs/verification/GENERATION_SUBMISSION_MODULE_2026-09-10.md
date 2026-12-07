# Generation Submit And Recovery Module - 2026-09-10

Status: locally verified. This is one F13 stage,
not completion of F13, the product plan, deployment or real-GPU acceptance.
Production, installed agents, ComfyUI, mining and real media were not changed.

## Ownership And Behavior

- `generation-submission.js` owns start, persistence, reads, timeout/backoff,
  cancellation, page lifecycle and the optional ComfyUI progress socket. Public
  boundaries and records have JSDoc. `generate.js` retains presentation only;
  the old recovery/poll/POST/socket and global pointer owners were removed.
- The required module loads before the page controller. Missing module or
  incompatible saved payload blocks dispatch and leaves a recovery action.
- The ordinary payload adapter and upload controller remain shared with draft
  and preflight. A cryptographically random request ID is persisted before the
  only POST. Recovery never calls start or replays a launch.
- Account-scoped, per-request browser pointers contain no prompt, parameters or
  media. Separate terminal and cancelling keys are monotonic under stale writes
  from another tab. Unknown requests have no automatic 24-hour expiry. An old
  global pointer is retired only after its account-owned binding is confirmed.
- Unconfirmed rejection first closes the request ID. Closing a bound request
  does not stop execution; explicit cancellation proceeds through the existing
  owned job/batch API and retains intent through reload or lost replies.
- Authentication failures stop background reads. Hidden pages slow reads;
  pagehide aborts them and closes the socket; pageshow reconciles the same ID.
  Deadlines use monotonic time, separate from persisted wall-clock timestamps.
- Only matching prompt IDs update WebSocket progress. Disconnect reconnects with
  backoff and retains HTTP fallback. Completed status without files reads the
  retained, permission-filtered job media. Sensitive reveal and native video
  playback remain intact.
- The previous output remains until acceptance, with a previous-result label.
  Recovery, cancellation and sign-in precede that media. Accepted jobs clear the
  old active output; accepted batches hand off to the task workspace.
- A delayed draft can restore editor fields without changing the current studio
  pane. Firefox two-tab acceptance exposed the old wizard-step restore selecting
  Configure after the pending job had already opened Result; automatic restore
  now preserves the pane, with a deterministic delayed-response browser test.

## Durable Server Closure

Migration 92 adds `generation_submissions` keyed by owner, kind and request ID.
It backfills existing single jobs and batches. Creation and closure lock that
receipt before other job/batch locks, then bind or close it in the same database
transaction. Closed IDs cannot create jobs. Bound IDs whose history was pruned
cannot create new jobs either. Compact receipts have no job-cascade FK and are
not pruned with task history; deleting the owning account removes its receipts.
An unbound legacy execution request is uncertain, never automatically closed.

Authenticated GET `/generate/submission` is owner-scoped and no-store. Absent
receipts return unknown, not cancelled. CSRF-protected POST
`/generate/submission/close` has bounded strict fields and returns an existing
binding unchanged or durably closes absent creation. The ordinary run and batch
paths reject closed/pruned IDs. Existing recovery reconciliation is shared and
preserves tracing; it does not re-execute a prompt. These routes do not bypass
existing GPU admission, job cancellation, ownership or quota contracts.

Retention and restore documentation records the new permanent compact receipts.
A full database dump includes them; an old snapshot cannot prove closure of
newer IDs. Rolling back to an old binary can bypass the new receipt contract and
is not a safe binary-only rollback after this feature has been used. This stage
did not perform a full restore drill or authorize production activation.

## Verification

Deterministic JS tests include lost/late replies, identity validation, auth and
storage errors, cancellation, deadlines, pause/resume, sensitive media, partial
batches, transport boundaries, legacy ownership and stale cross-tab writes.
The final full Node run passed all 296 tests (52 in the submission module).

Browser acceptance uses the isolated preview at `http://127.0.0.1:18114`, with
synthetic HTTP/WebSocket fixtures and locally served raster/video assets. It
does not send a prompt to ComfyUI. The preview is not an execution service; its
default synthetic batch fixtures are not server-closure acceptance evidence.
Real server closure is exercised separately against isolated PostgreSQL by the
Go HTTP/Store/migration tests.

Backend tests cover owner isolation, methods, bounded/strict fields, CSRF,
unknown lookup, close versus late single/batch POST, closure of a bound job
without falsely cancelling it, pruned history, legacy uncertain binding,
concurrent claim/close and batch rollback. Migration tests backfill twice,
validate constraints and retain receipts across history deletion and account
deletion according to the ownership policy.

- Full `go test -p 1 -count 1 -timeout 240s ./...` passed with isolated PostgreSQL
  and the real Python guard fixtures enabled: database 44.537 s, Gateway
  142.133 s, Store 52.823 s, all other packages passed. This run preceded the
  last one-line JS pane fix; the full Gateway package was repeated after that
  fix and passed in 153.457 s. No backend code changed between those runs.
- Final `-race -p 1 -count 2` addressed GenerationSubmission, Dispatch, Batch,
  Repeat and Client tests passed: database 12.192 s, Store 7.877 s, Gateway
  41.568 s. Full `go vet ./...` and Windows amd64 `CGO_ENABLED=0 go build ./...`
  passed. Cross-built programs were not installed or executed.
- Broad Chromium passed 305 scenarios at 390/768/1440/1920, with 15 intentional
  duplicate payload-fixture skips, in 12.3 minutes. This includes submission,
  dispatch, module absence, draft/payload/uploads, job-source, repeat,
  postprocessing, both studio themes and LoRA use/verification. This broad run
  used the preview before the final one-line pane fix.
- After rebuilding only the synthetic preview, final Firefox passed 44 tests
  in 3.1 minutes and final WebKit passed 44 in 3.5 minutes. Both include
  submission, drafts, module absence, playable recovered video, two-tab
  cancellation and deterministic delayed-draft restoration at 390/1440.
- Final expanded Chromium after the pane fix passed all 104 tests in 6.0 minutes
  across 390/768/1440/1920, including drafts, submission, required-module states
  and both studio themes. No runtime edits followed these final browser checks.

No screenshot golden was changed for this stage. Desktop/mobile queue and
recovered-video captures were visually inspected: reachable actions, visible
raster/video, no clipping or overlapping controls. Tests assert playable
nonblank media, sensitive reveal, scoped progress and no extra launch POST.

The temporary database was verified as network `none`, no ports/mounts and
tmpfs-only data, then removed after all database tests finished. Shared module
and build caches and the loopback-only preview were retained. Evidence is in
`artifacts/f13-submission-final-chromium`, `f13-submission-final-pane`,
`f13-submission-final-firefox` and `f13-submission-final-webkit`.
All required command sessions finished; `git diff --check` passed.

## Remaining Scope

F13 assistant/results orchestration and shared loading/error boundaries remain.
F14 release/rollback/CI, F15 collections, remaining redesign acceptance and the
earlier installed-core/real-GPU rollout criteria remain open. No Git commit,
production deployment, real configuration change or agent restart was made.
