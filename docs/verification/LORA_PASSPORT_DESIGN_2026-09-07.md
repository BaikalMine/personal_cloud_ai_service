# LoRA Passport and Verification

Status: server passport implemented and locally verified. See
[server evidence](LORA_PASSPORT_SERVER_2026-09-07.md). F08/D07 not accepted.
Task thumbnail derivatives are locally verified; they are not LoRA quality tests.

## Baseline Evidence

- `domain.LoraTrainingJob` already records profile ID, base-model display name,
  immutable dataset snapshot ID/hash, seed, training parameters, artifact name
  and byte count. It does not record model/adapter hashes or tuner revision.
- `trainingagent.jobRecord.ProfileSnapshot` was saved on submission, but
  `Controller.run` resolved the profile from current configuration. The server
  stage now binds the recorded profile; the rest of F08 remains open.
- `trainingagent/backup.go` has bounded-context streaming digests and profile
  snapshots. Backup-time evidence must not be presented as training-time evidence.
- `loratraining.JobStatus` had no provenance envelope. The server stage adds and
  persists it from actual execution, not current catalog names. Older agent
  responses and historical jobs keep explicit missing evidence.

## Delivery Contract

1. Bind execution to its recorded profile, capture versioned provenance before
   training, and hash the actual model components and installed adapter. Record
   the tuner revision and relevant profile settings. Detect file changes during
   digest capture; never label a filename or configured version as a verified hash.
   Distinguish source and normalized model identities where normalization applies.
2. Persist the immutable execution passport with the existing training job and
   expose an owner-scoped, permission-checked public representation. Do not expose
   host paths, credentials or raw logs in the passport. Missing legacy evidence
   remains unknown; absence of current base files is an availability warning.
3. Put existing LoRA and saved datasets first in D07. LoRA details show trigger,
   family, compatible available models, passport and own verification results.
   Use existing theme tokens, shell and controls. Dataset cover and verification
   result must remain visibly distinct. Use and Verify are primary actions;
   download/delete and logs are secondary. Do not invent a Resume action.
4. Build verification plans with identical prompt/seed/model, a no-LoRA baseline
   and explicit adapter weights. Show the number of runs and applicable budget
   before submission, then use ordinary generation batches and GPU coordination.
   Persist the comparison's exact settings and result membership. Retry cannot
   silently change the base, adapter or dataset, or duplicate an accepted batch.
5. Compare full images with useful framing/zoom and inspect subject, background,
   detail and lighting. Loss is not visual quality. Train Again uses the recorded
   dataset snapshot and explicit new submission, never implicit retraining.

## Verification Boundary

Use unit tests, synthetic model files, isolated PostgreSQL, mock agent/generation
services and read-only UI fixtures first. Test old-agent compatibility, restart,
hash mismatch/change, denied ownership/family access, missing model/snapshot,
parameter identity, explicit batch counts and idempotent submission. Verify the
LoRA library/details and mobile flow in both themes before browser acceptance.
Real GPU quality comparisons and production rollout remain separate acceptance
work; do not invoke or restart production services to implement this stage.
