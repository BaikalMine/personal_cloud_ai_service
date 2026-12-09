package database

// A draft is intentionally not assignable to the registered migration catalog.
// Assign the next unused version only when the inference executor enforces
// the AutoVerification source and permission fences at claim and cancellation,
// and after checking the exact deployed migration history and dependent drafts.
type migrationDraft struct {
	name       string
	statements []string
}

var loraAutoVerificationInferenceMigration = migrationDraft{name: "lora_auto_verification_inference", statements: []string{
	`ALTER TABLE gpu_work DROP CONSTRAINT gpu_work_kind_check,
	 ADD CONSTRAINT gpu_work_kind_check CHECK(kind IN ('generation','lora_training','lora_caption','prompt_assistant','harness_ultra','lora_auto_verification'))`,
	`CREATE TABLE lora_auto_verification_inferences (
	 verification_id BIGINT PRIMARY KEY REFERENCES lora_auto_verifications(id) ON DELETE RESTRICT,
	 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
	 inference_work_id TEXT NOT NULL UNIQUE REFERENCES gpu_inference_requests(id) ON DELETE RESTRICT,
	 metadata_cipher BYTEA NOT NULL CHECK(octet_length(metadata_cipher) BETWEEN 1 AND 65536),
	 receipt_cipher BYTEA NOT NULL CHECK(octet_length(receipt_cipher) BETWEEN 1 AND 65536),
	 snapshot_id TEXT NOT NULL,
	 snapshot_sha256 TEXT NOT NULL CHECK(snapshot_sha256 ~ '^[a-f0-9]{64}$'),
	 generation_job_id TEXT NOT NULL,
	 media_id BIGINT NOT NULL CHECK(media_id>0),
	 media_sha256 TEXT NOT NULL CHECK(media_sha256 ~ '^[a-f0-9]{64}$'),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE lora_auto_verification_inference_assets (
	 verification_id BIGINT NOT NULL REFERENCES lora_auto_verification_inferences(verification_id) ON DELETE CASCADE,
	 position INTEGER NOT NULL CHECK(position BETWEEN 0 AND 3),
	 asset_id TEXT NOT NULL,
	 asset_sha256 TEXT NOT NULL CHECK(asset_sha256 ~ '^[a-f0-9]{64}$'),
	 PRIMARY KEY(verification_id,position), UNIQUE(verification_id,asset_id)
	)`,
}}
