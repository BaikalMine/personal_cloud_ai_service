package database

// Staged only; no Flux dispatch is enabled by this migration.
var loraAutoInputPlanMigration = migration{version: 113, name: "lora_auto_input_plan", statements: []string{
	`ALTER TABLE comfy_input_assets ADD COLUMN lora_auto_pin BOOLEAN NOT NULL DEFAULT false`,
	`CREATE TABLE lora_auto_input_plans (
 training_job_id BIGINT NOT NULL REFERENCES lora_training_jobs(id) ON DELETE RESTRICT,
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 model_id TEXT NOT NULL CHECK(char_length(model_id) BETWEEN 1 AND 3000),
 model_sha256 TEXT NOT NULL CHECK(model_sha256 ~ '^[a-f0-9]{64}$'),
 snapshot_id TEXT NOT NULL REFERENCES lora_dataset_snapshots(id) ON DELETE RESTRICT,
 snapshot_sha256 TEXT NOT NULL CHECK(snapshot_sha256 ~ '^[a-f0-9]{64}$'),
 snapshot_cipher BYTEA NOT NULL CHECK(octet_length(snapshot_cipher) BETWEEN 1 AND 524352),
 catalog_sha256 TEXT NOT NULL CHECK(catalog_sha256 ~ '^[a-f0-9]{64}$'),
 catalog_cipher BYTEA NOT NULL CHECK(octet_length(catalog_cipher) BETWEEN 1 AND 4194304),
 image_id TEXT NOT NULL CHECK(image_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 asset_id TEXT NOT NULL REFERENCES lora_dataset_assets(id) ON DELETE RESTRICT,
 asset_sha256 TEXT NOT NULL CHECK(asset_sha256 ~ '^[a-f0-9]{64}$'),
 input_id TEXT NOT NULL UNIQUE CHECK(input_id ~ '^[A-Za-z0-9_-]{32,128}$'),
 request_id TEXT NOT NULL UNIQUE CHECK(request_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 batch_id TEXT NOT NULL UNIQUE CHECK(batch_id ~ '^[A-Za-z0-9_-]{16,96}$'),
 state TEXT NOT NULL DEFAULT 'reserved' CHECK(state IN ('reserved','unknown','stored','bound')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(training_job_id,model_sha256)
)`,
	`CREATE FUNCTION protect_lora_auto_input_identity() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF (NEW.training_job_id,NEW.user_id,NEW.model_id,NEW.model_sha256,NEW.snapshot_id,NEW.snapshot_sha256,NEW.snapshot_cipher,NEW.catalog_sha256,NEW.catalog_cipher,NEW.image_id,NEW.asset_id,NEW.asset_sha256,NEW.input_id,NEW.request_id,NEW.batch_id)
   IS DISTINCT FROM (OLD.training_job_id,OLD.user_id,OLD.model_id,OLD.model_sha256,OLD.snapshot_id,OLD.snapshot_sha256,OLD.snapshot_cipher,OLD.catalog_sha256,OLD.catalog_cipher,OLD.image_id,OLD.asset_id,OLD.asset_sha256,OLD.input_id,OLD.request_id,OLD.batch_id) THEN
   RAISE EXCEPTION 'automatic LoRA input identity is immutable' USING ERRCODE='23514';
  END IF;
  IF NOT ((OLD.state='reserved' AND NEW.state IN ('reserved','unknown')) OR (OLD.state='unknown' AND NEW.state IN ('unknown','stored')) OR (OLD.state='stored' AND NEW.state IN ('stored','bound')) OR (OLD.state='bound' AND NEW.state='bound')) THEN
   RAISE EXCEPTION 'invalid automatic LoRA input transition' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END $$`,
	`CREATE TRIGGER lora_auto_input_identity_guard BEFORE UPDATE ON lora_auto_input_plans FOR EACH ROW EXECUTE FUNCTION protect_lora_auto_input_identity()`,
	`CREATE FUNCTION protect_lora_auto_pinned_asset() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF OLD.lora_auto_pin AND ((NEW.id,NEW.user_id,NEW.filename,NEW.subfolder,NEW.storage_type,NEW.size_bytes,NEW.content_hash)
   IS DISTINCT FROM (OLD.id,OLD.user_id,OLD.filename,OLD.subfolder,OLD.storage_type,OLD.size_bytes,OLD.content_hash) OR
   (OLD.state='stored' AND NEW.state<>'stored') OR
   (NOT NEW.lora_auto_pin AND NOT EXISTS(SELECT 1 FROM lora_auto_input_plans p WHERE p.input_id=OLD.id AND p.state='bound'))) THEN
   RAISE EXCEPTION 'automatic LoRA input is pinned' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END $$`,
	`CREATE TRIGGER lora_auto_pinned_asset_guard BEFORE UPDATE ON comfy_input_assets FOR EACH ROW EXECUTE FUNCTION protect_lora_auto_pinned_asset()`,
	`CREATE FUNCTION prevent_lora_auto_pinned_asset_delete() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF OLD.lora_auto_pin THEN RAISE EXCEPTION 'automatic LoRA input is pinned' USING ERRCODE='23514'; END IF;
  RETURN OLD;
 END $$`,
	`CREATE TRIGGER lora_auto_pinned_asset_delete_guard BEFORE DELETE ON comfy_input_assets FOR EACH ROW EXECUTE FUNCTION prevent_lora_auto_pinned_asset_delete()`,
	`CREATE OR REPLACE FUNCTION lora_deletion_gpu_active(training_id BIGINT) RETURNS BOOLEAN LANGUAGE sql AS $$
 SELECT EXISTS(SELECT 1 FROM lora_auto_input_plans WHERE training_job_id=training_id AND state<>'bound') OR EXISTS (
  SELECT 1 FROM lora_auto_verifications v JOIN gpu_work w ON w.kind='lora_auto_verification' AND w.job_key='lora-auto-verification:'||v.id::text
  LEFT JOIN gpu_inference_requests r ON r.id=w.id WHERE v.training_job_id=training_id AND (
   w.state NOT IN ('released','cancelled') OR
   (r.id IS NOT NULL AND (r.state NOT IN ('completed','not_dispatched','stopped') OR r.completion_code NOT IN ('executor_terminal','request_not_dispatched','executor_stopped') OR
    NOT EXISTS (SELECT 1 FROM gpu_work_events e WHERE e.work_id=w.id AND e.state=w.state AND e.code=r.completion_code))) OR
   (r.id IS NULL AND NOT ((w.state='cancelled' AND w.phase='reserved' AND w.external_id='') OR
    EXISTS (SELECT 1 FROM gpu_work_events e WHERE e.work_id=w.id AND e.state=w.state AND e.code='request_not_dispatched'))) OR
   EXISTS (SELECT 1 FROM gpu_executor_permits p WHERE p.work_id=w.id AND p.state IN ('reserved','running'))
  )
 )
 $$`,
	`CREATE FUNCTION cleanup_bound_lora_auto_inputs() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF EXISTS(SELECT 1 FROM lora_auto_input_plans WHERE training_job_id=OLD.id AND state<>'bound') THEN
   RAISE EXCEPTION 'LoRA GPU work is active or uncertain' USING ERRCODE='55P03';
  END IF;
  DELETE FROM lora_auto_input_plans WHERE training_job_id=OLD.id AND state='bound';
  RETURN OLD;
 END $$`,
	`CREATE TRIGGER a_lora_auto_input_training_delete BEFORE DELETE ON lora_training_jobs FOR EACH ROW EXECUTE FUNCTION cleanup_bound_lora_auto_inputs()`,
	`CREATE FUNCTION cleanup_bound_lora_owner_inputs() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  PERFORM id FROM lora_training_jobs WHERE user_id=OLD.id ORDER BY id FOR UPDATE;
  IF EXISTS(SELECT 1 FROM lora_auto_input_plans WHERE user_id=OLD.id AND state<>'bound') THEN
   RAISE EXCEPTION 'LoRA GPU work is active or uncertain' USING ERRCODE='55P03';
  END IF;
  DELETE FROM lora_auto_input_plans WHERE user_id=OLD.id AND state='bound';
  RETURN OLD;
 END $$`,
	`CREATE TRIGGER a_lora_auto_input_owner_delete BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION cleanup_bound_lora_owner_inputs()`,
}}
