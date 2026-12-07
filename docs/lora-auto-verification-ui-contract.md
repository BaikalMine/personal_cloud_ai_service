# LoRA result UI integration

The result workspace reads the existing authenticated `GET /api/lora-training/usage/{job_id}` after training completes. It renders the returned `message` and `models` entries (`id`, `name`, `available`, `reason`). This is a compatibility inspection, not an image-quality assessment or durable automated verification. Refresh repeats the inspection. No review decision is persisted.

The existing `/api/lora-training/verifications` API is a separately confirmed, manual generation comparison. It does not provide automatic post-training verification.

Automatic assessments, generated previews and their settings, and persistent candidate review are not wired. A future backend contract needs authenticated job-scoped status and failure states, per-candidate assessment, actual generation settings and access-controlled preview URLs, plus scheduling, storage and retention semantics. A separate explicit decision API is needed before the UI can save a candidate choice. No endpoint for those capabilities is assumed here.
