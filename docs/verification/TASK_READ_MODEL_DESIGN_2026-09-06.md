# F07: common task read model design

Status: design record; the read-only API is now implemented and covered by a
[separate verification report](TASK_READ_MODEL_2026-09-06.md). This records the
source contracts inspected after commit `01e7a2f`; the design itself is not
acceptance evidence for a working common task section.
Real-GPU acceptance and model baseline approval remain outstanding. This work
must not change production services or invoke actual GPU work.

## Initial implementation boundary

Build an owner-scoped read-only projection over durable generation, LoRA training
and caption jobs. Preserve their existing state machines and action endpoints.
The first API slice must support type/state/name-or-ID/date filters, stable
keyset pagination, current status, last activity, available actions and links to
the source detail APIs. No public UI route or deep link may be invented before
its actual implementation exists.

Use a repeatable-read database snapshot for list, count and revision, so a state
change cannot be omitted by reading old rows followed by a newer revision.
Introduce an owner-scoped task revision rather than reusing the global generation
revision. Changes relevant to the projection must advance it transactionally.
The later F12 shared event hub remains independent work; do not claim that a new
per-connection polling endpoint is the completed hub.

Sort pagination by immutable creation time plus source kind and public ID. Updates
must not reorder already loaded pages. A cursor should bind the owner and filters;
ownership remains enforced in every SQL query, not delegated to the cursor.
Search must not require bulk decryption of stored prompts. Plain model names,
training names, dataset names and IDs are the available first search fields.

## Source contracts

- `generation_jobs`: native cancellation-requested timestamps and cancellable
  states; terminal states completed/failed/cancelled/expired. Payloads are
  encrypted. The existing detail adapter checks payload decoding for retry.
- `generation_batches`: already a durable parent with state derived from child
  jobs. Preserve batch identity/position in the projection; final D06 must display
  one expandable package, not pretend twenty children are unrelated work.
- `lora_training_jobs`: native stages, reported integer progress, cancellation
  timestamp and artifact metadata. Queued work must not display a percentage.
  Download requires completed state plus a named artifact.
- `lora_caption_jobs`: queued/running/completed/failed/cancelled, explicit cancel
  flag, status/error, dataset/image IDs and expiry. Requests are persisted one
  image at a time. Explicit retry resets the same job ID after checking prior
  inference settlement. Do not infer a historical run ID from attempt count.
- Captions currently have no durable submitted-series entity. Grouping all jobs
  by dataset would not preserve the user's submitted series, especially after
  reuse/retry. Proper series grouping and one completion notification per series
  remain separate F07 requirements, not fulfilled by the first native-job feed.

`gpu_work` uses generation/training public IDs as job keys. Direct caption work
uses `captionID:runToken`; durable captions also retain `inference_work_id`.
Waiting, held and uncertain are distinct. Queue position is only meaningful when
it uses the real admission ordering: eligible waiting work, readiness deadline,
cancellation/account checks, priority head start and deterministic ID tie-break.
Do not fabricate position, ETA or progress when those observations are unavailable.
An unknown executor or a transport failure is not proof that the task failed.

## Access and routes

Inspect `App` route registration before adding endpoints. The new feed is for the
current owner's work, even when that owner is an administrator. Existing admin
cross-user APIs must not be reused as an ownership bypass.

- Generation access uses quick-generation permissions; per-template permissions
  additionally constrain retry/create actions.
- Training/captions require administrator role or `CanTrainImageLora`.
- Training page is `/train-lora`, not `/lora-training`.
- Training detail is `/api/lora-training/jobs/{publicID}`; download/cancel/delete
  actions are `/train-lora/{publicID}/download|cancel|delete`.
- Caption detail/actions are `/api/lora-training/caption/{id}` and its
  `/cancel|retry` suffixes. Dataset APIs are under `/api/lora-datasets`.
- Generation UI already accepts `/generate?job={publicID}`. Verify exact JSON
  detail/action routes in `app.go` before returning them from a new adapter.
- Training cards currently have `data-job-id`, but no job deep-link selection was
  found in the inspected JavaScript. That needs real UI implementation before a
  common task row can promise to return directly to the selected training.

## Notifications and remaining delivery

Existing notifications are generation-only: schema version 46 has a non-null,
unique `generation_job_id`, the store uses an inner join to generation jobs, and
the active count includes only generations. The JS browser tag and failure style
also assume generation. Extending this requires a source-aware contract, not just
new notification text. Caption series need stable identity and retry semantics
before emitting series-level completion events.

The common owner projection and consistent revisions are now verified on an
isolated PostgreSQL instance. Next: connect a real task UI and complete actions,
grouping, notifications, reconnect deduplication, expiry and browser acceptance.
F07/D06 and the overall goal stay open until their full criteria are demonstrated.
