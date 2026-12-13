package database

var loraAutoVerificationPlanMigration = migration{version: 105, name: "lora_auto_verification_plans", statements: []string{
	`CREATE TABLE lora_auto_verification_plans (
 training_job_id BIGINT PRIMARY KEY REFERENCES lora_training_jobs(id) ON DELETE CASCADE,
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 image_limit INTEGER NOT NULL CHECK(image_limit BETWEEN 3 AND 600),
 plan_cipher BYTEA NOT NULL CHECK(octet_length(plan_cipher) BETWEEN 1 AND 4194304),
 plan_sha256 TEXT NOT NULL CHECK(plan_sha256 ~ '^[a-f0-9]{64}$'),
 catalog_cipher BYTEA CHECK(catalog_cipher IS NULL OR octet_length(catalog_cipher) BETWEEN 1 AND 4194304),
 catalog_sha256 TEXT CHECK(catalog_sha256 IS NULL OR catalog_sha256 ~ '^[a-f0-9]{64}$'),
 catalog_count INTEGER CHECK(catalog_count IS NULL OR catalog_count BETWEEN 0 AND 10000),
 CHECK((catalog_cipher IS NULL AND catalog_sha256 IS NULL AND catalog_count IS NULL) OR (catalog_cipher IS NOT NULL AND catalog_sha256 IS NOT NULL AND catalog_count IS NOT NULL)),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`,
	`CREATE TABLE lora_auto_verification_model_plans (
 training_job_id BIGINT NOT NULL REFERENCES lora_auto_verification_plans(training_job_id) ON DELETE CASCADE,
 model_sha256 TEXT NOT NULL CHECK(model_sha256 ~ '^[a-f0-9]{64}$'),
 model_id TEXT NOT NULL CHECK(char_length(model_id) BETWEEN 1 AND 3000),
 plan_cipher BYTEA NOT NULL CHECK(octet_length(plan_cipher) BETWEEN 1 AND 4194304),
 plan_sha256 TEXT NOT NULL CHECK(plan_sha256 ~ '^[a-f0-9]{64}$'),
 request_id TEXT NOT NULL UNIQUE CHECK(request_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 batch_id TEXT NOT NULL UNIQUE CHECK(batch_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 image_count INTEGER NOT NULL CHECK(image_count BETWEEN 0 AND 20),
 state TEXT NOT NULL CHECK(state IN ('prepared','unknown','submitted','skipped','budget_exhausted')),
 reason TEXT NOT NULL DEFAULT '' CHECK(reason IN ('','reference_unavailable','budget_exhausted')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(training_job_id,model_sha256),
 CHECK((state IN ('prepared','unknown','submitted') AND image_count>0 AND reason='') OR (state='skipped' AND image_count=0 AND reason='reference_unavailable') OR (state='budget_exhausted' AND image_count>0 AND reason='budget_exhausted'))
)`,
}}
