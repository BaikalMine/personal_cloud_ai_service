package database

// Deliberately unregistered: rollout requires the vision executor and deletion
// paths to be deployed and tested together. Version 110 belongs to vision.
var loraDeletionBarrierMigration = migration{version: 111, name: "lora_deletion_barrier", statements: []string{
	`ALTER TABLE lora_training_jobs ADD COLUMN deletion_pending BOOLEAN NOT NULL DEFAULT false`,
	`CREATE FUNCTION lora_deletion_gpu_active(training_id BIGINT) RETURNS BOOLEAN LANGUAGE sql AS $$
 SELECT EXISTS (
  SELECT 1 FROM lora_auto_verifications v
  JOIN gpu_work w ON w.kind='lora_auto_verification' AND w.job_key='lora-auto-verification:'||v.id::text
  LEFT JOIN gpu_inference_requests r ON r.id=w.id
  WHERE v.training_job_id=training_id AND (
   w.state NOT IN ('released','cancelled') OR
   (r.id IS NOT NULL AND (r.state NOT IN ('completed','not_dispatched','stopped') OR
    r.completion_code NOT IN ('executor_terminal','request_not_dispatched','executor_stopped') OR
    NOT EXISTS (SELECT 1 FROM gpu_work_events e WHERE e.work_id=w.id AND e.state=w.state AND e.code=r.completion_code))) OR
   (r.id IS NULL AND NOT ((w.state='cancelled' AND w.phase='reserved' AND w.external_id='') OR
    EXISTS (SELECT 1 FROM gpu_work_events e WHERE e.work_id=w.id AND e.state=w.state AND e.code='request_not_dispatched'))) OR
   EXISTS (SELECT 1 FROM gpu_executor_permits p WHERE p.work_id=w.id AND p.state IN ('reserved','running'))
  )
 )
 $$`,
	`CREATE FUNCTION begin_lora_deletion(training_id BIGINT) RETURNS BOOLEAN LANGUAGE plpgsql AS $$
 BEGIN
  UPDATE lora_training_jobs SET deletion_pending=true WHERE id=training_id AND state IN ('completed','failed','cancelled');
  IF NOT FOUND THEN RETURN NULL; END IF;
  RETURN NOT lora_deletion_gpu_active(training_id);
 END $$`,
	`CREATE FUNCTION fence_lora_auto_gpu_enqueue() RETURNS trigger LANGUAGE plpgsql AS $$
 DECLARE allowed BOOLEAN;
 BEGIN
  IF NEW.kind <> 'lora_auto_verification' THEN RETURN NEW; END IF;
  SELECT NOT t.deletion_pending INTO allowed FROM lora_auto_verifications v
   JOIN lora_training_jobs t ON t.id=v.training_job_id AND t.user_id=v.user_id
   WHERE NEW.job_key='lora-auto-verification:'||v.id::text AND NEW.user_id=v.user_id
   FOR SHARE OF t;
  IF allowed IS DISTINCT FROM true THEN RAISE EXCEPTION 'LoRA deletion pending or source unavailable' USING ERRCODE='55P03'; END IF;
  RETURN NEW;
 END $$`,
	`CREATE TRIGGER lora_deletion_enqueue_fence BEFORE INSERT ON gpu_work FOR EACH ROW EXECUTE FUNCTION fence_lora_auto_gpu_enqueue()`,
	`CREATE TRIGGER lora_deletion_retry_fence BEFORE UPDATE OF state ON gpu_work FOR EACH ROW
 WHEN (OLD.state IN ('released','cancelled') AND NEW.state NOT IN ('released','cancelled'))
 EXECUTE FUNCTION fence_lora_auto_gpu_enqueue()`,
	`CREATE FUNCTION guard_lora_training_deletion() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF EXISTS(SELECT 1 FROM lora_auto_verifications WHERE training_job_id=OLD.id) AND NOT OLD.deletion_pending THEN
   RAISE EXCEPTION 'LoRA deletion barrier required' USING ERRCODE='55P03';
  END IF;
  IF lora_deletion_gpu_active(OLD.id) THEN RAISE EXCEPTION 'LoRA GPU work is active or uncertain' USING ERRCODE='55P03'; END IF;
  DELETE FROM lora_auto_verification_finalizations WHERE verification_id IN (SELECT id FROM lora_auto_verifications WHERE training_job_id=OLD.id);
  DELETE FROM lora_auto_verification_inferences WHERE verification_id IN (SELECT id FROM lora_auto_verifications WHERE training_job_id=OLD.id);
  RETURN OLD;
 END $$`,
	`CREATE TRIGGER lora_deletion_guard BEFORE DELETE ON lora_training_jobs FOR EACH ROW EXECUTE FUNCTION guard_lora_training_deletion()`,
	`CREATE FUNCTION guard_lora_owner_deletion() RETURNS trigger LANGUAGE plpgsql AS $$
 DECLARE active BOOLEAN;
 BEGIN
  PERFORM id FROM lora_training_jobs WHERE user_id=OLD.id ORDER BY id FOR UPDATE;
  IF EXISTS(SELECT 1 FROM lora_auto_verifications v JOIN lora_training_jobs t ON t.id=v.training_job_id
   WHERE (v.user_id=OLD.id OR t.user_id=OLD.id) AND v.user_id IS DISTINCT FROM t.user_id) THEN
   RAISE EXCEPTION 'inconsistent LoRA verification owner' USING ERRCODE='23514';
  END IF;
  SELECT EXISTS(SELECT 1 FROM lora_training_jobs t WHERE t.user_id=OLD.id AND lora_deletion_gpu_active(t.id)) INTO active;
  IF active THEN RAISE EXCEPTION 'LoRA GPU work is active or uncertain' USING ERRCODE='55P03'; END IF;
  DELETE FROM lora_auto_verification_finalizations WHERE verification_id IN (SELECT id FROM lora_auto_verifications WHERE user_id=OLD.id);
  DELETE FROM lora_auto_verification_inferences WHERE user_id=OLD.id;
  DELETE FROM lora_auto_verifications WHERE user_id=OLD.id;
  DELETE FROM lora_private_previews WHERE user_id=OLD.id;
  UPDATE lora_training_jobs SET dataset_snapshot_id=NULL WHERE user_id=OLD.id AND dataset_snapshot_id IN
   (SELECT id FROM lora_dataset_snapshots WHERE user_id=OLD.id);
  RETURN OLD;
 END $$`,
	`CREATE TRIGGER lora_owner_deletion_guard BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION guard_lora_owner_deletion()`,
}}
