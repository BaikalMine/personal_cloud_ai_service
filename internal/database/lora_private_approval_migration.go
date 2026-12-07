package database

// Unregistered: migrations 106 and the conflicting 107 definitions must be
// resolved and tested before this schema can be activated.
var loraPrivateApprovalMigration = migration{version: 109, name: "lora_private_approvals", statements: []string{
	`CREATE TABLE lora_private_approvals (
 training_job_id BIGINT PRIMARY KEY REFERENCES lora_private_previews(training_job_id) ON DELETE CASCADE,
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 preview_media_id BIGINT NOT NULL CHECK(preview_media_id > 0),
 preview_revision BIGINT NOT NULL CHECK(preview_revision >= 0),
 verification_id BIGINT NOT NULL REFERENCES lora_auto_verifications(id) ON DELETE CASCADE,
 result_revision BIGINT NOT NULL CHECK(result_revision >= 0),
 result_sha256 TEXT NOT NULL CHECK(result_sha256 ~ '^[a-f0-9]{64}$'),
 preview_cipher_sha256 TEXT NOT NULL CHECK(preview_cipher_sha256 ~ '^[a-f0-9]{64}$'),
 result_cipher_sha256 TEXT NOT NULL CHECK(result_cipher_sha256 ~ '^[a-f0-9]{64}$'),
 preview_sensitive BOOLEAN NOT NULL,
 preview_visual_pending BOOLEAN NOT NULL,
 approved_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`,
}}
