package database

// Staged only. The schedule must be deployed with all its consumers together.
var loraAutoBudgetScheduleMigration = migration{version: 119, name: "lora_auto_budget_schedule", statements: []string{
	`CREATE TABLE lora_auto_budget_schedule (
 training_job_id BIGINT NOT NULL REFERENCES lora_training_jobs(id) ON DELETE CASCADE,
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 model_id TEXT NOT NULL CHECK(char_length(model_id) BETWEEN 1 AND 3000),
 model_sha256 TEXT NOT NULL CHECK(model_sha256 ~ '^[a-f0-9]{64}$'),
 catalog_sha256 TEXT NOT NULL CHECK(catalog_sha256 ~ '^[a-f0-9]{64}$'),
 request_sha256 TEXT NOT NULL CHECK(request_sha256 ~ '^[a-f0-9]{64}$'),
 request_id TEXT NOT NULL UNIQUE CHECK(request_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 batch_id TEXT NOT NULL UNIQUE CHECK(batch_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 image_count INTEGER NOT NULL CHECK(image_count BETWEEN 1 AND 20),
 position INTEGER NOT NULL CHECK(position>0),
 allocated BOOLEAN NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('reserved','failed','budget_exhausted')),
 reason TEXT NOT NULL DEFAULT '' CHECK(reason IN ('','input_preparation_failed')),
 CHECK((allocated AND ((state='reserved' AND reason='') OR (state='failed' AND reason='input_preparation_failed'))) OR (NOT allocated AND state='budget_exhausted' AND reason='')),
 PRIMARY KEY(training_job_id,model_sha256), UNIQUE(training_job_id,position)
)`,
	`CREATE FUNCTION protect_lora_auto_budget_schedule() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF (NEW.training_job_id,NEW.user_id,NEW.model_id,NEW.model_sha256,NEW.catalog_sha256,NEW.request_sha256,NEW.request_id,NEW.batch_id,NEW.image_count,NEW.position,NEW.allocated)
   IS DISTINCT FROM (OLD.training_job_id,OLD.user_id,OLD.model_id,OLD.model_sha256,OLD.catalog_sha256,OLD.request_sha256,OLD.request_id,OLD.batch_id,OLD.image_count,OLD.position,OLD.allocated)
   OR NOT ((OLD.state IN ('reserved','failed') AND NEW.state IN ('reserved','failed')) OR (OLD.state='budget_exhausted' AND NEW.state='budget_exhausted')) THEN
   RAISE EXCEPTION 'immutable automatic LoRA budget schedule' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END $$`,
	`CREATE TRIGGER lora_auto_budget_schedule_guard BEFORE UPDATE ON lora_auto_budget_schedule FOR EACH ROW EXECUTE FUNCTION protect_lora_auto_budget_schedule()`,
}}
