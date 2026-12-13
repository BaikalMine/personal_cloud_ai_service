package database

var loraAutoVerificationMigration = migration{version: 104, name: "lora_auto_verification_progress", statements: []string{
	`CREATE TABLE lora_auto_verifications (
  id BIGSERIAL PRIMARY KEY,
  training_job_id BIGINT NOT NULL REFERENCES lora_training_jobs(id) ON DELETE CASCADE,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  model_id TEXT NOT NULL CHECK(char_length(model_id) BETWEEN 1 AND 3000),
  model_sha256 TEXT NOT NULL CHECK(model_sha256 ~ '^[a-f0-9]{64}$'),
  config_sha256 TEXT NOT NULL CHECK(config_sha256 ~ '^[a-f0-9]{64}$'),
  state TEXT NOT NULL DEFAULT 'queued' CHECK(state IN ('queued','running','completed','failed','cancelled')),
  progress INTEGER NOT NULL DEFAULT 0 CHECK(progress BETWEEN 0 AND 100),
  revision BIGINT NOT NULL DEFAULT 0 CHECK(revision >= 0),
  result_cipher BYTEA NOT NULL DEFAULT ''::bytea CHECK(octet_length(result_cipher) <= 4194304),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(training_job_id,model_sha256), CHECK(state <> 'completed' OR progress = 100)
 )`,
	`CREATE TABLE lora_auto_verification_operations (
  verification_id BIGINT NOT NULL REFERENCES lora_auto_verifications(id) ON DELETE CASCADE,
  operation_id TEXT NOT NULL CHECK(char_length(operation_id) BETWEEN 16 AND 96 AND operation_id ~ '^[A-Za-z0-9_-]+$'),
  payload_sha256 TEXT NOT NULL CHECK(payload_sha256 ~ '^[a-f0-9]{64}$'),
  revision BIGINT NOT NULL CHECK(revision > 0), created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY(verification_id,operation_id)
 )`,
}}
