package database

// Staged only; migrations 114 and 115 belong to mining. No dispatch is enabled.
var loraAutoBudgetMigration = migration{version: 116, name: "lora_auto_budget_reservations", statements: []string{
	`CREATE TABLE lora_auto_budget_reservations (
 training_job_id BIGINT NOT NULL REFERENCES lora_training_jobs(id) ON DELETE CASCADE,
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 model_id TEXT NOT NULL CHECK(char_length(model_id) BETWEEN 1 AND 3000),
 model_sha256 TEXT NOT NULL CHECK(model_sha256 ~ '^[a-f0-9]{64}$'),
 catalog_sha256 TEXT NOT NULL CHECK(catalog_sha256 ~ '^[a-f0-9]{64}$'),
 request_sha256 TEXT NOT NULL CHECK(request_sha256 ~ '^[a-f0-9]{64}$'),
 request_id TEXT NOT NULL UNIQUE CHECK(request_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 batch_id TEXT NOT NULL UNIQUE CHECK(batch_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 input_id TEXT NOT NULL UNIQUE CHECK(input_id ~ '^[A-Za-z0-9_-]{32,128}$'),
 image_count INTEGER NOT NULL CHECK(image_count BETWEEN 1 AND 20),
 state TEXT NOT NULL CHECK(state IN ('reserved','budget_exhausted','cancelled','consumed')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(training_job_id,model_sha256)
)`,
	`CREATE FUNCTION protect_lora_auto_budget_identity() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF (NEW.training_job_id,NEW.user_id,NEW.model_id,NEW.model_sha256,NEW.catalog_sha256,NEW.request_sha256,NEW.request_id,NEW.batch_id,NEW.input_id,NEW.image_count)
   IS DISTINCT FROM (OLD.training_job_id,OLD.user_id,OLD.model_id,OLD.model_sha256,OLD.catalog_sha256,OLD.request_sha256,OLD.request_id,OLD.batch_id,OLD.input_id,OLD.image_count) OR
   NOT ((OLD.state='reserved' AND NEW.state IN ('reserved','cancelled','consumed')) OR (OLD.state=NEW.state AND OLD.state IN ('budget_exhausted','cancelled','consumed'))) THEN
   RAISE EXCEPTION 'automatic LoRA budget identity or transition changed' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END $$`,
	`CREATE TRIGGER lora_auto_budget_identity_guard BEFORE UPDATE ON lora_auto_budget_reservations FOR EACH ROW EXECUTE FUNCTION protect_lora_auto_budget_identity()`,
	`ALTER TABLE lora_auto_input_plans DROP CONSTRAINT lora_auto_input_plans_state_check,
 ADD CONSTRAINT lora_auto_input_plans_state_check CHECK(state IN ('reserved','unknown','stored','bound','cancelled')),
 ADD COLUMN terminal_reason TEXT NOT NULL DEFAULT '' CHECK(terminal_reason IN ('','budget_exhausted','cancelled')),
 ADD CONSTRAINT lora_auto_input_terminal_check CHECK((state='cancelled' AND terminal_reason<>'') OR (state<>'cancelled' AND terminal_reason=''))`,
	`CREATE OR REPLACE FUNCTION protect_lora_auto_input_identity() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF (NEW.training_job_id,NEW.user_id,NEW.model_id,NEW.model_sha256,NEW.snapshot_id,NEW.snapshot_sha256,NEW.snapshot_cipher,NEW.catalog_sha256,NEW.catalog_cipher,NEW.image_id,NEW.asset_id,NEW.asset_sha256,NEW.input_id,NEW.request_id,NEW.batch_id)
   IS DISTINCT FROM (OLD.training_job_id,OLD.user_id,OLD.model_id,OLD.model_sha256,OLD.snapshot_id,OLD.snapshot_sha256,OLD.snapshot_cipher,OLD.catalog_sha256,OLD.catalog_cipher,OLD.image_id,OLD.asset_id,OLD.asset_sha256,OLD.input_id,OLD.request_id,OLD.batch_id) OR
   NOT ((OLD.state='reserved' AND NEW.state IN ('reserved','unknown','cancelled')) OR (OLD.state='unknown' AND NEW.state IN ('unknown','stored')) OR (OLD.state='stored' AND NEW.state IN ('stored','bound')) OR (OLD.state=NEW.state AND OLD.state IN ('bound','cancelled'))) OR
   (OLD.state='cancelled' AND NEW.terminal_reason IS DISTINCT FROM OLD.terminal_reason) THEN
   RAISE EXCEPTION 'invalid automatic LoRA input identity or transition' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END $$`,
	`CREATE OR REPLACE FUNCTION protect_lora_auto_pinned_asset() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF OLD.lora_auto_pin AND ((NEW.id,NEW.user_id,NEW.filename,NEW.subfolder,NEW.storage_type,NEW.size_bytes,NEW.content_hash)
   IS DISTINCT FROM (OLD.id,OLD.user_id,OLD.filename,OLD.subfolder,OLD.storage_type,OLD.size_bytes,OLD.content_hash) OR
   (OLD.state='stored' AND NEW.state<>'stored') OR
   (NOT NEW.lora_auto_pin AND NOT EXISTS(SELECT 1 FROM lora_auto_input_plans p WHERE p.input_id=OLD.id AND p.state IN ('bound','cancelled')))) THEN
   RAISE EXCEPTION 'automatic LoRA input is pinned' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END $$`,
	`CREATE OR REPLACE FUNCTION cleanup_bound_lora_auto_inputs() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF EXISTS(SELECT 1 FROM lora_auto_input_plans WHERE training_job_id=OLD.id AND state NOT IN ('bound','cancelled')) THEN RAISE EXCEPTION 'LoRA GPU work is active or uncertain' USING ERRCODE='55P03'; END IF;
  DELETE FROM lora_auto_input_plans WHERE training_job_id=OLD.id AND state IN ('bound','cancelled'); RETURN OLD;
 END $$`,
	`CREATE OR REPLACE FUNCTION cleanup_bound_lora_owner_inputs() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  PERFORM id FROM lora_training_jobs WHERE user_id=OLD.id ORDER BY id FOR UPDATE;
  IF EXISTS(SELECT 1 FROM lora_auto_input_plans WHERE user_id=OLD.id AND state NOT IN ('bound','cancelled')) THEN RAISE EXCEPTION 'LoRA GPU work is active or uncertain' USING ERRCODE='55P03'; END IF;
  DELETE FROM lora_auto_input_plans WHERE user_id=OLD.id AND state IN ('bound','cancelled'); RETURN OLD;
 END $$`,
	`CREATE OR REPLACE FUNCTION lora_deletion_gpu_active(training_id BIGINT) RETURNS BOOLEAN LANGUAGE sql AS $$
 SELECT EXISTS(SELECT 1 FROM lora_auto_input_plans WHERE training_job_id=training_id AND state NOT IN ('bound','cancelled')) OR EXISTS (
  SELECT 1 FROM lora_auto_verifications v JOIN gpu_work w ON w.kind='lora_auto_verification' AND w.job_key='lora-auto-verification:'||v.id::text
  LEFT JOIN gpu_inference_requests r ON r.id=w.id WHERE v.training_job_id=training_id AND (
   w.state NOT IN ('released','cancelled') OR
   (r.id IS NOT NULL AND (r.state NOT IN ('completed','not_dispatched','stopped') OR r.completion_code NOT IN ('executor_terminal','request_not_dispatched','executor_stopped') OR NOT EXISTS (SELECT 1 FROM gpu_work_events e WHERE e.work_id=w.id AND e.state=w.state AND e.code=r.completion_code))) OR
   (r.id IS NULL AND NOT ((w.state='cancelled' AND w.phase='reserved' AND w.external_id='') OR EXISTS (SELECT 1 FROM gpu_work_events e WHERE e.work_id=w.id AND e.state=w.state AND e.code='request_not_dispatched'))) OR
   EXISTS (SELECT 1 FROM gpu_executor_permits p WHERE p.work_id=w.id AND p.state IN ('reserved','running'))))
 $$`,
}}
