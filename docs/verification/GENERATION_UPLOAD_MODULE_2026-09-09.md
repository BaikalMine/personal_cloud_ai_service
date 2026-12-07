# F13: Generation Upload Ownership

## Scope

Local implementation of the upload boundary within F13. This does not complete
the draft, assistant, submit/recovery and results decomposition, the parameter
adapter criterion, or the overall product/redesign plan.

The existing Go templates, UMD modules, CSS, routes and workflow parameters are
preserved. No production service, installed agent, ComfyUI process, GPU/mining
state or real user media was changed. Tests use synthetic preview responses.

## Ownership And Contracts

- `generation-media.js` owns device/gallery transport and the upload controller.
  Its JSDoc describes upload/prepare callbacks and source-identity requirements.
- Images, audio and video use the same transport implementation. Device uploads
  retain multipart `image`, `type=input`, `overwrite=true`, same-origin cookies
  and the existing type-specific endpoints. Gallery reuse retains form-encoded
  CSRF and media ID. Response values remain `subfolder/name`.
- Autosave and preflight share an in-flight request for the same field/source.
  Replacements have separate ownership; an older response cannot commit or
  remove a newer pending request. All still-running transports remain counted.
- Preparation serially uploads active sources, checks the selection and pending
  inputs again, and revalidates missing/required assets before marking ready.
- `generate.js` supplies form reads, availability policy and presentation writes.
  It no longer contains a second image HTTP implementation, AV multipart logic,
  an upload map or a separate preparation-promise lifecycle.
- Inactive sources still participate in draft autosave, not generation inputs.
  A late failure cannot overwrite the status of a newer successfully loaded file.
- Missing media-module code fails closed with a reload message in preflight;
  it does not use a second, independently maintained transport implementation.
  Other page modules still initialize, as covered by the module-absence test.
- Batch/form synchronization preserves the submit button's text node when its
  label has not changed. The browser tests found that replacing it on prompt
  blur discarded WebKit's native click before any submit event. The diagnostic
  confirmed pointer-down/up without click before the fix, and click/submit
  afterward. No manual click dispatch or browser-specific workaround was added.

## Verification

- All 224 JS tests passed after the final runtime changes. The 18 new tests
  cover shared requests, replacement ordering, switching back to an old source,
  source removal, retry/error cleanup, serial/shared prepare, final validation,
  exact multipart/gallery payloads and malformed/unsupported transport inputs.
- All Go packages passed without PostgreSQL using the isolated test image,
  `COMFY_GUARD_TEST_PYTHON=python3` and sources mounted read-only. Database
  integration tests requiring `TEST_DATABASE_URL` were not run for this JS-only
  change; no SQL or backend runtime code changed.
- Final Chromium: 56/56 at 390/768/1440/1920. Covers the new uploads, existing
  draft restoration/conflicts/expiry/AV, generation dispatch/recovery and studio
  scenarios, including both themes and viewport-overflow checks.
- Firefox: 6/6 new upload scenarios at 390 and 1440.
- WebKit: 12/12, two passes of all new scenarios at 390 and 1440 after the
  submit-label fix. The prior `f13-upload-webkit` run (2 passes/4 failures)
  is superseded; it is retained as evidence of the lost native-click defect.
- Final Chromium desktop/mobile screenshots were visually inspected. Media,
  result/error text and controls render without overlap. No baselines changed.

Final artifacts: `artifacts/f13-upload-accepted`,
`artifacts/f13-upload-firefox-accepted`, `artifacts/f13-upload-webkit-accepted`.
The earlier `f13-upload-ui` run had 48 passes and
8 failures from two incorrect new test expectations: preflight disables its
own button and presents upload errors in preflight, not the result status.
The explicit form-validity check passed; no numeric-control defect was found.

Preview: `http://127.0.0.1:18113/preview/generate`, container
`gateway-f13-upload-preview-20260909`, loopback-only. Existing previews remain
untouched. No test database was created. The remaining F13 module boundaries,
F14/F15, remaining redesign and production/real-GPU acceptance stay open.
