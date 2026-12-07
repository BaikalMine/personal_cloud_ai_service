# LoRA A/B Confirmation, Submission and Comparison

Status: implemented and locally verified. This extends the
[persisted membership stage](LORA_VERIFICATION_STORAGE_2026-09-07.md), not a
production rollout or proof of trained-adapter visual quality.

## Implemented Path

The LoRA inspector opens the existing editable generation form with a verified
source/model and explicit test mode. The first prompt and exact seed share the
ordinary editor; additional prompt/seed cases and adapter weights are preserved
in the server draft. The ordinary batch builder is hidden in this mode.

`POST /api/lora-training/verifications/quote` rechecks installed adapter identity,
current model compatibility and effective rights. It prepares the entire matrix
without submitting GPU work and returns the exact image count, quota and required
workflow adapters. An authenticated, purpose-bound five-minute confirmation binds
the owner, request ID, source, canonical form/plan, prepared graph and adapter
evidence. Changes to parameters, the source or effective preparation require a
new confirmation.

`POST /api/lora-training/verifications/enqueue` rechecks that evidence and uses
the ordinary durable batch store and dispatcher. Baseline and weighted variants
share prompt, seed, model and common settings; the tested adapter name and both
strengths are empty/zero in the baseline. Required workflow adapters remain.
The existing transaction persists encrypted settings, membership and quota once.
A committed retry can recover after confirmation expiry or source deletion, but
cannot match a different owner/source/digest.

The browser persists only the pending source/request IDs before sending. If that
write fails, it sends no jobs. Lost responses recover through a read by the same
request ID, never an automatic second submission. Repeated unchanged blur/change
events do not invalidate a current confirmation; actual changes still do.

Owner-scoped GET queries provide comparison, source history and request recovery.
The comparison groups full-size images by prompt/seed, keeping baseline, deleted
members and failures in their recorded positions. Full-image viewing supports
fit/1:1, download and Escape. History, normal task links and batch history reopen
the saved comparison. Cancellation targets the existing ordinary batch. Hidden
pages stop comparison polling, and access denial clears comparison images.

## Verification

- Full `go test -p 1 -count=1 ./...` with separate disposable PostgreSQL passed.
  `go vet ./...` passed. No production database or real GPU executor was used.
- The expanded gateway/store `-run LoraVerification -count=3` run passed after
  adding checks for initial confirmation expiry, disabled users and the exact
  encrypted child payloads. The same packages passed the targeted race detector.
- The real PostgreSQL API fixture proves: quote creates nothing; enqueue reserves
  exactly three child jobs/charges; retry adds neither jobs nor charges; modified
  parameters/adapter evidence are rejected; foreign access fails; stored plans are
  encrypted; source/result deletion preserves history; an already committed
  expired retry remains recoverable. Stored children retain seed/model/prompt,
  explicit membership and baseline/0.5/1 adapter strengths.
- JavaScript unit suite: 155 passed. All 36 static JavaScript files passed syntax
  checks. The surrounding draft/source/batch regressions remain covered.
- Broad browser regression: Chromium 96 passed; WebKit 88 passed. These cover
  library, passport, source handoff and the verification surface together.
- Eight verification scenarios at 390/768/1440/1920 px passed in Chromium,
  Firefox and WebKit, 32 in each engine. Both themes and additional 320 px checks
  cover setup/comparison. Cases include stale and expired confirmation, lost
  response/reload recovery, saved extra cases/weights, history/access loss,
  cancellation and refusal to send without recovery storage.
- Final label-only polish was followed by the complete Chromium 32-case run.
  Firefox and WebKit each passed two additional narrow-screen setup/comparison
  cases after that final label change, including the button text-width assertion.
- Screenshots were inspected on desktop and 320/390 px. Axe checks on comparison
  report no serious/critical violations. Inspection found an inherited preview
  grid-area narrowing the first image and a clipped 320 px submit label; both
  were corrected. The submit now says `Проверить LoRA`, and its own scroll width
  is checked, in addition to document overflow.

WebKit initially lost the submit click when a blur/change handler replaced the
button text between pointerdown and pointerup. Recorded events demonstrated the
missing click; retaining the unchanged DOM restored click/submit. Temporary event
instrumentation was removed. The tests also wait for an acknowledged draft save
before reload; this does not close the earlier F01 early-unload limitation.

Artifacts: `artifacts/lora-check-chromium-final`,
`artifacts/lora-check-webkit-final`, `artifacts/lora-verification-chromium-final`,
`artifacts/lora-verification-firefox-acceptance`,
`artifacts/lora-verification-webkit-acceptance` and their final-copy follow-ups.
The test database, its anonymous volume and API test network were removed.
The read-only fixture preview remains on `http://127.0.0.1:18092`.

## Remaining Work

F08/D07 are not closed: Train Again must restore the exact recorded dataset
snapshot and training settings; the four-step training surface and complete
end-user acceptance remain. Real GPU output quality, mixed resource scenarios,
deployment compatibility and rollout remain separate gates. Fixture images are
interface evidence only, not outputs from the described prompts or proof that
the tested adapter improves subject/background/detail/light/overall quality.

The existing Gateway and Windows agent must be released together with their
required migrations and inspection capability. Production, ComfyUI, mining and
training processes were not changed by this acceptance stage.
