# Mobile Dock Scroll Recovery

Scope: D03/D10 mobile generation editor, following the reported dead scroll
area above the fixed Create/Check panel. Deployed on 2026-09-19 at 16:49 MSK.

The mobile editor previously retained a fixed viewport-derived height and an
inner scrollport, with padding reserved for the detached fixed dock. Mobile
now uses natural editor height and document scrolling. The dock remains fixed
above navigation; its measured height still reserves space at the end of the
editor. Desktop layout is unchanged.

## Evidence

- `artifacts/playwright/dock-touch-20260919`: 2 Chromium tests passed.
  CDP touch swipes 20px above the dock scroll the document with the summary
  collapsed and expanded. Hit testing excludes the dock at that point.
  Existing checks cover three viewport heights, bottom alignment, last-field
  reachability, result-tab hiding and keyboard-open static positioning.
- `artifacts/playwright/studio-regression-20260919`: 22/26 initially passed.
  Four mobile assertions assumed the entire editor fitted above the dock.
  All 13 desktop tests and six mobile option tests passed.
- Those four assertions now check last-field reachability after document
  scrolling, retaining the original geometric non-occlusion requirement.
  `artifacts/playwright/studio-mobile-recheck-20260919`: all 7 mobile studio
  and summary tests passed, including both-theme scenarios.
- The JPEG `mobile-dock-scroll.jpg` from the earlier
  `dock-scroll-20260919` run was visually inspected.

The initial UI verification did not include deployment, physical phone
validation, or Firefox/WebKit touch validation. Deployment evidence follows
below. No real GPU generation was used. D03/D10 remain open.

## Frozen Release Candidate

`artifacts/production-release-20260919-ui2` contains a verified 1,107-file
snapshot derived from the deployed UI1 manifest. Only `generate.js` (signed
mobile input) and `studio.css` (document scrolling) differ. Backend, templates,
database migrations and unfinished workspace features are excluded.

The offline build produced `ai-gateway-ready:20260919-ui2`, version
`v2026.09.19-ui.2`, image ID
`sha256:92c4a139555c73a4db79c467c75831be809b1c35ad9e25b0878fda2cd14ffe1c`.
`build-result.json` records version output, binary hash and source manifest
hash. Runtime base was checked against the deployed UI1 image ID.

`artifacts/playwright/ui2-frozen-20260919`: 5 mobile dock and summary tests
passed against a preview compiled from the frozen source, not the current
workspace. Touch coverage includes heights 714 and 844, collapsed/expanded
summary, and center-column swipes 20px and 80px above the panel. The temporary
preview container was stopped and removed. This is not a production-binary
startup rehearsal or an authenticated production acceptance test.

Remaining before activation: candidate startup rehearsal, fresh workload
preflight, guarded deployment and served-asset verification. Production was
still healthy on UI1 when inspected during this preparation.

## Activation

The preceding activation gates were completed at 16:49 MSK. The exact candidate
started against the hash-verified restored schema-94 snapshot in a network-none
namespace. Health, readiness, login and both embedded asset hashes passed.
Temporary rehearsal containers were removed. Fresh production preflight found
no active managed GPU work, generation, training, inference or mining leases;
ComfyUI queue was empty. Only the Gateway image reference was changed.

`deployment-result.json` records successful activation of container
`a891afa6856d62a9d0907dd570b2c811ebba06547aeefa68e4c45e95f490d22b`.
Public/admin login, health, readiness and ComfyUI HTTP checks passed.
Both modified assets matched the frozen manifest through localhost and
`https://ai.neurodock.ru`. SRBMiner PID 155056 and its start time
2026-09-19T16:47:33+03:00 were unchanged. No database restore or agent restart
occurred. The UI1 image and previous compose file remain available for rollback.
Physical-phone acceptance remains outstanding.
