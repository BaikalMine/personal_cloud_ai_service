# Generation Payload And Draft Module Verification

Scope: local F13 implementation. Production, installed agents, ComfyUI, GPU
admission and real media were not changed. F13 and the overall roadmap remain
open; assistant, submit/recovery and results orchestration still need work.

## Ownership

- `generation-payload.js` owns named-control lookup, active-family LoRA scoping,
  saved parameter application, selection validation, launch serialization and
  draft serialization. Ordinary model parameters are discovered from the form,
  not copied into a second model-specific parameter list.
- Successful native scalar controls define launch parameters. Localized numbers
  are normalized for launch; disabled controls and inactive media remain in the
  draft. Raw file objects never enter either scalar request body. LoRA choices
  are applied in numeric slot order before their strengths.
- Assistant provenance, editor state and media references have explicit state
  inputs. Page bindings still render the task-specific editor and own its DOM.
- `generation-draft.js` owns transport, dirty subscriptions, restore suppression,
  advanced disclosure state and background upload attempts. It uses the existing
  versioned controller and the shared media upload controller. Text saves before
  background files; a stale failure cannot replace a new source's status.
- Saved draft and job-source selection is validated before presentation changes.
  Incompatible drafts remain conflicts requiring an explicit decision; neither
  the draft nor the editor is silently replaced with a default workflow.
- A missing required payload module disables generation submission and offers
  reload. No duplicate serialization fallback is retained in `generate.js`.
- The public adapter and session APIs have JSDoc contracts. This is not yet the
  full F13 common loading/error or submit/recovery lifecycle implementation.

## Verification

Before changing runtime serialization, five workflow fixtures captured ten text
goldens from the compiled preceding upload implementation: launch and draft for
Krea text, Krea edit, Flux edit, MiniMax frames and MiniMax references. These are
wire-format fixtures, not screenshots. Subsequent checks do not update them.
No existing PNG baseline was updated.

- 243 JavaScript tests passed, including ten new payload tests, eight draft
  session/transport tests and required-module absence coverage.
- Initial post-extraction Chromium desktop run: 17 passed, including all ten
  wire-format comparisons, draft conflicts/deletion, four reference slots,
  optional audio/video, expiry and job-source transfer without dispatch.
- New browser error checks cover blocked native form submission, reload recovery,
  incompatible draft rejection and explicit retry without partial mutation.
  Their first expectation incorrectly requested `error` instead of the existing
  protective `conflict` state; the test was corrected, not the controller.
- Chromium responsive extraction run: 61 passed at 390/768/1440/1920; 15
  intentionally skipped duplicate wire-format fixtures outside desktop. The
  five canonical workflow fixtures all passed without updating their goldens.
- Firefox initially passed 14/16 but exposed independent native form restoration
  after draft deletion. A diagnostic verified the server returned no draft and
  the UI reported no saved draft while the old prompt returned on reload.
  `autocomplete="off"` now leaves restoration to the versioned draft. Final
  Firefox rerun passed all 16 at 390/1440, including explicit server-absence
  assertions and retained current form contents immediately after deletion.
- Comparing against the older F12 preview was inconclusive: that preview did not
  finish draft initialization. It is not evidence of a pre-existing regression.
- WebKit passed all 16 at 390/1440 after the final form attribute change.
- Full `go test -p 1 -count 1 -timeout 240s ./...` passed after final runtime and
  template changes. Static tests check the module load order, every production
  JS route and explicit application ownership of form restoration.
- Final expanded Chromium after the form attribute change: 89 passed, 15
  intentionally skipped duplicate wire fixtures, 4.0 minutes. In addition to the
  payload/draft/error/job-source cases, this checks both studio themes, all image
  and video modes, inactive reference exclusion, restored reference roles and
  shared uploads at 390/768/1440/1920.
- Final desktop dark and mobile light studio screenshots and desktop/mobile
  recovery screenshots were inspected. Actions and text fit their containers;
  no CSS or existing PNG baseline changed. `git diff --check` passed.

Final browser evidence is in `artifacts/f13-payload-draft-final`,
`artifacts/f13-payload-draft-firefox-final` and
`artifacts/f13-payload-draft-webkit-final`. All verification commands finished.
The synthetic preview remains at `http://127.0.0.1:18113/preview/generate`.

The Go check does not set `TEST_DATABASE_URL`; PostgreSQL integration tests are
not claimed by this frontend-only stage. Preview is synthetic and loopback-only.
Unknown generation POST/recovery behavior is unchanged and remains a separate
F13 boundary requiring backend idempotency analysis before modification.
