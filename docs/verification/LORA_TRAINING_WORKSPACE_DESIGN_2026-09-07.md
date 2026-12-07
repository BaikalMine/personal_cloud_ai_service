# Four-Step LoRA Training Workspace

Status: implemented; local acceptance recorded in
`LORA_TRAINING_WORKSPACE_2026-09-07.md`. This document is the D07 design contract,
not proof of production deployment or real GPU execution. Exact Train Again
was completed separately in `LORA_REPEAT_2026-09-07.md`.

## Product Gate

- Project: an existing private AI workbench for creators training personal
  image adapters. Objects are a saved dataset, immutable version, caption job,
  training run, installed LoRA and its passport/comparisons.
- Surface: operational setup workflow, not a landing page. Entry comes from
  My LoRAs, a saved dataset, a retained version or a specific caption task.
- Primary task: prepare material, inspect individual captions, review training
  settings, then follow the submitted run and inspect/use its result.
- First decision: continue a saved dataset or prepare a new one. Success is a
  saved, reviewed dataset submitted once through the existing training queue,
  with an accessible result and recoverable editing state.
- Information order: dataset identity/save state, four stage controls, current
  task surface, then its next action. Actual images are the visual emphasis in
  the caption stage; model/runtime details belong to training/result.
- Recovery: existing autosave, version restoration, conflict/fork, upload retry,
  caption retry/cancel and protection of manual edits remain authoritative.
  Stage changes do not reset or disable form values. A failed network read is
  not a failed training run; no automatic training resubmission is introduced.
- Mobile: one selected frame and its caption, a horizontal frame strip,
  previous/next actions and reachable stage navigation. Training actions must
  never cover fields or facts at 320 px or 200% zoom.
- Foundation: existing Go templates, native form/dialog controls, Lucide,
  Manrope and shared neutral/mint/cyan/coral tokens. No new framework or media
  assets; uploaded/saved dataset images remain inspectable and unaltered.
- Vocabulary: Material, Captions, Training, Result, Saved, Source Dataset,
  Train Again. Do not expose leases, spool paths or worker implementation names.

## Direction

The training workspace follows the actual lifecycle of one dataset and one run.
Compact stage navigation and persistent save state replace the long numbered
form and instructional sidebar. The distinctive working element is the paired
thumbnail grid and selected-image caption editor, with an immutable trigger
prefix rather than a freeform field for multiple frames.

Keep the existing visual language and server contracts. Replace the page
composition and individual-caption presentation, not dataset orchestration,
caption matching, GPU admission or the training agent.

## Required Stages

1. Material: name, trigger, concept type, saved/new dataset, file naming and
   image upload/reuse. ZIP, version and persistence operations stay available.
2. Captions: desktop thumbnail grid on the left, selected photo/caption on the
   right; mobile selected photo and bottom strip. Include/exclude, order,
   removal, quality recommendations, sequential assistant and single-frame
   actions remain usable. The trigger is a separate fixed prefix. Full-image
   modal remains available without duplicating the underlying caption state.
3. Training: available compatible profile/base, preset, resolution, disclosed
   actual preset values and launch summary. Show precise validation/disabled
   reasons and a path back to the responsible stage. Preserve existing numeric
   training semantics; do not invent new unsupported custom parameters.
4. Result: the selected/new run, real state/progress/error, existing cancel and
   download behavior, retained dataset identity and passport/check/use paths.
   The complete historical library remains on My LoRAs, not below the form.

Navigation may visit unfinished stages without submitting work. Only explicit
launch submits. Use hidden stage panels without disabling their values; handle
validation by revealing the responsible stage before focusing/reporting an
invalid field. Preserve the current dataset/image/asset/version URL contract.
The selected run/stage must survive reload without fabricating another run.

## Existing Implementation Map

- `templates/lora_training.html`: current all-at-once identity/profile/dataset/
  preset form, toolbar, instructional sidebar, full history and caption modal.
- `static/lora-dataset-editor.js`: owns the saved controller, upload files,
  asset URLs, caption jobs, quality, manual edits, import/export/version and
  submit. Its `fields` list and `settings()` use FormData; do not disable hidden
  stage fields. It publishes through `renderState` and `renderItems` and emits
  `lora-training-created` with the new job. Add a narrow view/state bridge for
  the new presentation rather than a second copy of the dataset state.
- `static/lora-dataset-state.js`: keeps epochs, autosave and conflict handling.
  `onChange` kinds are load/list/items/status; initial creation publishes list,
  while actual load/import/reset publishes load. Do not reset the stage merely
  because autosave assigned an ID to a new dataset.
- `static/lora-caption-panel.js`: already separates trigger/body and binds
  `view`, `edit`, `describe`, `save`. Extend this presentation to an inline
  surface and retain the full-photo dialog instead of duplicating edit logic.
- `static/lora-training.js`: currently polls all history every three seconds.
  Replace the editor's history surface with focused run presentation and
  bounded, visibility-aware polling. The library/tasks already own full history.
- `lora_dataset_training.go`: existing encrypted immutable archive and submit
  remain the server launch path. No real training is authorized by UI checks.
- `lora_training.go`: editor routing currently recognizes dataset/version/new,
  and job APIs support focused result reads. Result URL support must deliberately
  retain the correct owner-scoped run rather than selecting a latest job.
- `static/style.css`: the old training layout begins around line 2005. Remove
  obsolete layout/guide owners when migrating; preserve shared admin/job and
  dataset dialog styles. Prefer one dedicated training-workspace stylesheet.

## Verification

Add explicit four-stage journey tests, no launch on navigation/reload, hidden
field validation, restored stage/run, source version, save/conflict preservation
and result error/connection states. Verify thumbnail selection, fixed trigger,
manual edits versus late assistant answers, mobile strip and full-photo modal.

Existing affected suites include `lora-datasets.spec.cjs`,
`lora-caption-panel.spec.cjs`, `lora-quality.spec.cjs`, `gateway.spec.cjs`,
`assistant-browsers.spec.cjs` and `task-editor-links.spec.cjs`. Their current
per-card textarea selectors encode the old layout and must be migrated to real
selected-frame interactions while preserving each behavioral assertion.

Use the existing fixture photographs and isolated UI preview. Check both themes
at 390/768/1440/1920 px, plus 320 px, 1280 px and zoom 200%; meaningful loading,
empty/error/disabled states, keyboard/focus and image natural dimensions.
Run relevant Go/JS checks and Chromium/Firefox/WebKit acceptance. Record the
actual evidence before updating D07 status. Production and GPU stay untouched
until a separately agreed release/real-execution acceptance step.
