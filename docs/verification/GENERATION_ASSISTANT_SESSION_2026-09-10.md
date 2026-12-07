# Generation Assistant Session - 2026-09-10

Status: locally verified.
This is one F13 stage, not completion of the roadmap or a production release.
Production, installed agents, ComfyUI, mining and real media were not changed.

## Ownership

The existing `generation-assistant.js` now owns request construction, HTTP,
account-scoped job-pointer persistence, request context, source corrections,
review decisions and restored review state. Its public boundaries have JSDoc.
`generation-assistant-jobs.js` is unchanged and remains the sole durable
submit/get/cancel controller. There is no second job protocol or new asset file.

`generate.js` supplies the active-input adapter, named store slice, shared media
preparation and presentation callbacks. The old serial counters, busy/readiness
flags, correction map, job storage key, HTTP and decision orchestration were
removed from the page. A Go ownership test enforces the bindings and module load
order; VM and browser checks reject missing required assistant modules before
partially initializing the page.

## Preserved Contracts

- Requests retain prompt, template, profile, thinking mode, active image slots,
  roles, video mode/duration and applicable audio/video-presence flags. Sparse
  video reference labels map to the correct active source slots. Corrections
  remain bound to the uploaded source value and cannot transfer to a new photo.
- Shared uploads finish before constructing the request. Live context captures
  source identity and input values before awaits, including same-name audio/video
  replacement. Durable context encoding retains the existing field order and
  schema, so an already accepted assistant job still matches after reload.
- Explicit Apply/Keep decisions are serialized and must be acknowledged before
  the editor changes. A late acknowledgement cannot approve a changed prompt,
  proposal or model. Contradictory decisions and HTTP errors preserve both texts.
  Edits after applying save the newest text last; launch waits and checks again.
- The existing owner-scoped pointer stores only ID, expiry and cancellation
  intent, not prompts or media. Unchanged reads do not dirty the generation draft.
  Malformed/unavailable persistence blocks readiness instead of silently sending
  a new model request. This stage does not introduce per-request multi-tab
  journals or change the existing assistant-job expiry and cancellation policy.
- Restored manual and approved text is preserved. A completed server result with
  changed context is separately readable, not automatically applied. The result
  correlation ID must match its durable job ID.
- Pagehide fences late presentation and aborts the legacy fetch while suspending
  durable reads. Pageshow resumes the existing job without another model POST.
  The legacy endpoint is never automatically retried; an interrupted response
  remains unconfirmed. Its existing server deadline is retained.

## Verification

The isolated preview is `http://127.0.0.1:18115/preview/generate`. Browser requests
use synthetic fixtures and local assets, not a running model or ComfyUI.

- All 328 Node tests passed, including 31 new assistant-session cases for wire
  contracts, shared preparation, source identity, late answers/decisions, edited
  proposals, launch acknowledgement, restore, persistence and HTTP boundaries.
- All Go packages passed with `go test ./...` on an isolated network-disabled
  container. `go vet ./...`, Go formatting and `git diff --check` passed.
  Windows amd64 `CGO_ENABLED=0 go build ./...` passed without installing or
  executing the cross-built programs. No PostgreSQL integration run was performed
  in this frontend-only stage; the preceding submission stage has separate
  PostgreSQL/migration evidence, which is not claimed as new coverage here.
- Initial Chromium: 32 existing assistant and required-module cases passed.
  New addressable decision cases: 8 passed on mobile 390 and desktop 1440.
- Firefox passed 40 assistant/recovery/decision/required-module scenarios at
  mobile 390 and desktop 1440 in 2.8 minutes; WebKit passed the same 40 in
  3.1 minutes. Deliberately aborted lost-receipt and navigation SSE requests are
  fixture behavior, not ignored assertion failures.
- The broad Chromium run exposed an outdated studio fixture without
  `correlation_id`. The real legacy handler always returns that field, and
  missing identity must not create an approvable proposal. After correcting the
  fixture, all 16 studio scenarios at 390/768/1440/1920 passed in 1.1 minutes.
  Runtime code did not change. Broad Chromium finished with 193 passes, 15
  intentional viewport-independent payload-fixture skips and four failures of
  that same incomplete fixture, in 11.6 minutes. The running suite had already
  loaded the old fixture. The corrected 16-case studio run is the final evidence
  for that file; the entire 212-case suite was not rerun after the fixture edit.
- Dark mobile and light desktop panel screenshots were visually inspected:
  readable text, reachable actions, no overlap. The panel suite also checks
  focus, viewport overflow and serious/critical axe violations in both themes.

Artifacts: `artifacts/f13-assistant-first`, `f13-assistant-session`,
`f13-assistant-regression`, `f13-assistant-firefox`, `f13-assistant-webkit`,
`f13-assistant-studio-final`.
No screenshot baselines have been rewritten in this stage.

## Remaining Scope

F13 results orchestration and shared loading/error presentation remain open.
The extraction does not close real-GPU quality, installed-agent, full restore,
release/rollback, F14/F15 or D10 acceptance. There are no database, backend API,
CSS or template changes in this stage and no production deployment.
