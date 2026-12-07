# Restore The User's Original Prompt, 2026-09-21

## Behavior

The existing draft already retained the assistant request's original text.
Add `Вернуть мой текст` beside the assistant launcher after applying a proposal.
The action restores the original into the normal editable prompt, preserves the
assistant proposal, and uses the existing acknowledged `kept_original` decision.
No model request, new storage namespace, backend API or schema change is added.

Manual edits require confirmation. A blur-triggered edit save is serialized
before restoration without disabling the button before its click. A failed save
keeps the current text and allows explicit retry. Late replies cannot replace
new typing, a reset context or a departed page. Launch waits for restoration's
full local and server acknowledgement, not only its HTTP response. Completion
focuses the launcher, never a text area; mobile keyboards stay closed.

The current request's original is preserved, not a new multi-version prompt
history. Empty originals and proposals never applied do not expose the action.
Existing saved applied drafts support restoration after reload.

## Verification

- 44 assistant-session unit tests passed, including original restoration,
  retry, queued edit-save, duplicate clicks, launch ordering and stale replies.
- The final frozen candidate passed 88 browser cases in 4.8 minutes at 390/768/1440/1920px,
  with explicit 320px result controls, dark/light states, assistant recovery,
  cancellation and original restoration.
- The isolated preview uses a test-only overlay for the current durable-job
  fixture. Static files come from the frozen release source directory. The
  production binary does not contain this preview overlay.
- Final frozen-source server tests passed: gateway 140.119s, store 45.280s,
  moderation, thumbnails, config and gateway build.

## Combined Release

Candidate: `artifacts/production-release-20260921-resultui4`.
Version: `v2026.09.21-resultui.4`.
Base and rollback: `ai-gateway-ready:20260921-dlss2`.
Includes the compact result action bar from `RESULT_ACTIONS_2026-09-21.md`.
Only five production template/static files and the assistant-session test file
are allowlisted; unrelated model catalog, reference analysis and editor clipping
changes remain excluded. Age-safety rules and runtime/GPU components are unchanged.

Deployed at 15:34 MSK after fresh idle checks and a verified database backup/restore.
Image: `sha256:c9b68bbc98181655f4ea2db4f28daf225ac28ea6f7b0dbe929edea42ca9372a9`.
Authenticated production checks passed at 390px and 1440px: apply/restore,
keyboard focus, compact actions and exact hashes of all three changed static assets.
Assistant answers and queue states were synthetic; non-read requests were blocked
except for intercepted fixtures. No GPU or model jobs were submitted by the smoke.

Gateway, PostgreSQL and CPU moderator are healthy. ComfyUI, the owned executor,
PostgreSQL and CPU moderator were not restarted; schema remains 95. The same miner
process was present before and after the release. A real user job (274) started at
15:35 MSK after deployment and was confirmed running in ComfyUI during postflight.
No user job was stopped. Three unused resultui1/2/3 image tags were removed, retaining
the production resultui4 image and the DLSS2 rollback. Docker storage compaction
was not performed while a real generation was active.
