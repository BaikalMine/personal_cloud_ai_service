package database

// Not registered until the opt-in finalizer and executor are integration-tested.
var loraAutoVerificationFinalizationMigration = migration{version: 108, name: "lora_auto_verification_finalization", statements: []string{
	`ALTER TABLE lora_auto_verifications DROP CONSTRAINT lora_auto_verifications_state_check,
	 ADD CONSTRAINT lora_auto_verifications_state_check CHECK(state IN ('queued','running','completed','failed','cancelled','needs_review')),
	 ADD CONSTRAINT lora_auto_verifications_review_progress_check CHECK(state <> 'needs_review' OR progress = 100)`,
	`CREATE TABLE lora_auto_verification_finalizations (
	 verification_id BIGINT PRIMARY KEY REFERENCES lora_auto_verifications(id) ON DELETE RESTRICT,
	 inference_work_id TEXT NOT NULL UNIQUE REFERENCES gpu_inference_requests(id) ON DELETE RESTRICT,
	 response_sha256 TEXT NOT NULL CHECK(response_sha256 ~ '^[a-f0-9]{64}$'),
	 result_sha256 TEXT NOT NULL CHECK(result_sha256 ~ '^[a-f0-9]{64}$'),
	 lease_sha256 TEXT NOT NULL CHECK(lease_sha256 ~ '^[a-f0-9]{64}$'),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
}}
