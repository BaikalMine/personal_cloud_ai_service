# Generation Repeat: Edit Or Run

## Behavior

- Repeat opens the studio with the retained source recipe and does not submit
  generation. The API restores owned image slots (including slots 5-9), audio,
  and video through the existing draft asset view. Prompt, string seed, workflow,
  model, LoRA strengths, and reference roles remain editable.
- Missing/expired asset records are explicit unavailable draft assets. Raw input
  paths are removed from the values map; foreign-owned input paths are never
  returned as available. Database failure blocks restoration instead of silently
  dropping inputs. Import does not activate a batch or an assistant request.
- Repeat Immediately is a separate action. The compact result row uses a play
  icon with an accessible label and title. History/gallery offer labelled actions.
  It uses the saved job, not any modified studio draft.
- The existing checked repeat API still validates access, assets, models, quota,
  and dispatch constraints. Unchanged parameters launch once after the check.
  Missing optional model hashes alone do not require a second click. Actual
  differences require confirmation; blocked prerequisites cannot launch.
- Closing or hiding inspection clears immediate intent. Lost replies retain the
  same request ID, and recovery never silently creates another job. Active or
  uncertain studio submissions retain Check Status instead of resubmission.
- Batch branching uses the same restored asset views, while retaining its
  existing protection against late responses overwriting newer manual edits.

## Verification

The initial feature release passed 208 Playwright cases across 390/768/1440/1920
viewports, including 320px actions, dark/light modes, keyboard focus, media
decoding, loss of access, stale reads, draft conflicts, and batch operations.
Final immediate-mode correction passed another 64 targeted Playwright cases,
including both checked-ready and optional-hashes-unverified server states.

25 JavaScript controller tests passed. Full frozen server suites passed after
each candidate build; the final gateway suite took 129.606 s. Integration
coverage verifies owned, foreign, missing, ninth-image, audio, and video asset
restoration. Mobile and desktop result-action screenshots were inspected.

The first browser fixture run used an unsupported role string; the test was
corrected to `wardrobe_object`. A separate isolated preview lacked its portrait
fixture; the preview-only overlay now serves the existing test image. Neither
issue required a production behavior change.

The first real immediate check returned `unverified` because host file hashes
are disabled, with no parameter differences. It did not submit any GPU job.
The final controller handles this configuration as an explicit immediate-launch
intent while retaining confirmation for actual differences. No server validation
or checksum configuration was disabled by this change.

Production editing was verified using the authorized workflow-test account and
source job `2303de1de834acdbb2b30707`: original prompt, exact seed, model,
workflow, DLSS FG setting, and retained photo were restored. The edited form
passed preflight without re-uploading the photo and with zero generation POSTs.

Evidence is under `artifacts/production-release-20260921-repeat2/` (full UI and
initial production editing) and `artifacts/production-release-20260921-repeat3/`
(final candidate, targeted UI, journals, and final production checks). The source
was frozen from the preceding production snapshot, not copied wholesale from
the working tree. Schema remains 95. No ComfyUI/model/executor changes belong to
this release. The unused repeat1 Docker image was removed; recovery images
remain retained.

## Final Production Check

Release `v2026.09.21-repeat.3` was deployed at 19:15:11 Moscow time. Image:
`sha256:a4018cb182fa1c38cff3c3f857d6f6b6e0c4a13af34de5b7dfeaf62cc0e85ed3`.
The database backup was restored into an isolated PostgreSQL instance before
publication. Only Gateway was recreated; ComfyUI, text executor, moderator, and
PostgreSQL were unchanged.

One click on Repeat Immediately created exactly one job:
`8ba6cdd11fe723b3c81542ba`, Comfy prompt
`2cfb46d6-a1c2-4c2f-abc5-aa2d1683b38a`. It completed in 74 s. Database comparison
confirmed the original seed, model, workflow, and parent link. The retained video
was downloaded successfully through its owner-scoped media endpoint.

At 19:17:53, generation, GPU work, assistant, training, and mining-lease counts
were all zero. ComfyUI was idle, no native DLSS worker remained, Gateway and
moderator were healthy, and the owned executor was ready. Mining automatically
resumed at 19:17:06, PID 166040; GPU utilization was 100% at 488.76 W.
