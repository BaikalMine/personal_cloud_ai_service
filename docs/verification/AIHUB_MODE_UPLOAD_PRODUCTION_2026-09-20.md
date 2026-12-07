# AIHUB mode selection and mobile file upload

## Release

- Deployed 2026-09-20 21:23 MSK: `v2026.09.20-aihub.4`.
- Image: `ai-gateway-ready:20260920-aihub4-r2`.
- Digest: `sha256:cba928a9b7a2e820169538dcbaf2a3cdb4071f20b47f47100c14d1316921a46b`.
- Frozen production base: `production-release-20260920-aihub3-r2`.
- Overlay: only `generate.html`, `_generation_sections.html`, `generate.js`, `studio.css`.
- Schema remains 95. No GPU execution, mining, inference or database behavior changes.

## Changes

The editor now groups workflow selection, AIHUB output mode and model in that order. Compact segmented controls replace disconnected workflow cards, using existing theme tokens. The ordinary MiniMax option is explicitly labelled. Selected workflow buttons expose `aria-pressed`.

The original production workflow button itself was clickable in the test account. A separate state issue was reproduced: AIHUB forces the shared MiniMax mode to references, and switching back did not restore the user's previous frame mode. The prior ordinary mode is now restored. Clicking an already-selected workflow no longer resets its model defaults. Prompt contents are retained.

Video selection now includes supported filename extensions and an independent unrestricted file picker for Downloads/files. Both use the same existing upload lifecycle, limits and server validation. FileList contents are cloned via DataTransfer before resetting the secondary picker so repeated selection does not erase the canonical file input.

The original Android picker symptom could not be reproduced on a physical device here. A MIME-only accept list was present; filtering is a plausible cause, not a proven device-specific diagnosis. See [MDN accept documentation](https://developer.mozilla.org/en-US/docs/Web/HTML/Reference/Attributes/accept).

## Verification

- 470 JavaScript unit tests passed.
- Final browser run: 58 passed, 6 duplicate-viewport navigation cases skipped. Chromium at 390, 768, 1440 and 1920 px.
- Additional 320 px rendering: no horizontal overflow or clipped mode/workflow labels. Light and dark theme screenshots inspected.
- Tests cover all three AIHUB modes returning to ordinary MiniMax, frames/references restoration, image scenario return, prompt retention, nine-photo workflows, drafts, upload races, file chooser activation, empty/generic MIME, removal and re-selection.
- An initial secondary-picker test caught shared live FileList clearing. Fixed before the final passing runs.
- Firefox and WebKit browser binaries are unavailable. An earlier expanded run had four launch failures for those browsers; final Chromium results do not claim their coverage.
- Frozen Linux server tests passed: gateway, promptassistant, thumbnail, inference, mining, store, config and gateway build.
- Production authenticated smoke: three round trips between AIHUB and ordinary MiniMax, actual MP4 upload with `application/octet-stream` via the new file picker. Upload HTTP 200. No generation submitted and no page JavaScript errors.

## Operational Checks

Deployment waited for the active generation to finish. A PostgreSQL backup was restored into an isolated disposable instance and verified before the image switch. Only Gateway was recreated; ComfyUI, owned inference executor and PostgreSQL identity remained unchanged. Miner PID 163160 remained unchanged through deployment, with subsequent GPU utilization 100%.

Evidence is in `artifacts/production-release-20260920-aihub4-r2/`: immutable source manifest, test log, build result, deployment result, backup verification and `live-smoke.json`. The deployment receipt records authenticated smoke as pending at the deployment timestamp; the later successful `live-smoke.json` is the follow-up evidence.

Remaining verification: physical Android system picker behavior for the user's particular downloaded file. Supported server formats remain MP4, WEBM, MOV and MKV, with the existing 512 MB upload limit.
