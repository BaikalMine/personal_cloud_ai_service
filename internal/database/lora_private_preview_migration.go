package database

// Provisional fixture marker only: deployed 106 and ordinary-mining 107 are immutable.
// Do not register this draft without reviewing its dependent approval schema.
var loraPrivatePreviewMigration = migration{version: 126, name: "lora_private_previews", statements: []string{
	`ALTER TABLE content_events DROP CONSTRAINT content_events_service_check,
 ADD CONSTRAINT content_events_service_check CHECK(service IN ('comfyui','openwebui','ollama','lora_preview'))`,
	`ALTER TABLE content_events DROP CONSTRAINT content_events_kind_check,
 ADD CONSTRAINT content_events_kind_check CHECK(kind IN ('comfyui_prompt','openwebui_chat','prompt_assistant','lora_preview'))`,
	`CREATE TABLE lora_private_previews (
 training_job_id BIGINT PRIMARY KEY REFERENCES lora_training_jobs(id) ON DELETE CASCADE,
 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 event_id BIGINT NOT NULL UNIQUE REFERENCES content_events(id) ON DELETE RESTRICT,
 media_id BIGINT NOT NULL UNIQUE REFERENCES content_media(id) ON DELETE RESTRICT,
 source_batch_public_id TEXT NOT NULL CHECK(char_length(source_batch_public_id) BETWEEN 16 AND 96),
 source_generation_public_id TEXT NOT NULL CHECK(char_length(source_generation_public_id) BETWEEN 16 AND 96),
 source_model_id TEXT NOT NULL CHECK(char_length(source_model_id) BETWEEN 1 AND 3000),
 source_sha256 TEXT NOT NULL CHECK(source_sha256 ~ '^[a-f0-9]{64}$'),
 description_cipher BYTEA NOT NULL DEFAULT ''::bytea CHECK(octet_length(description_cipher) <= 65536),
 revision BIGINT NOT NULL DEFAULT 0 CHECK(revision >= 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`,
	`CREATE FUNCTION delete_lora_private_preview_event() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN DELETE FROM content_events WHERE id=OLD.event_id; RETURN OLD; END $$`,
	`CREATE TRIGGER lora_private_preview_delete AFTER DELETE ON lora_private_previews FOR EACH ROW EXECUTE FUNCTION delete_lora_private_preview_event()`,
	`CREATE FUNCTION protect_lora_private_preview_expiry() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF NEW.expires_at IS DISTINCT FROM OLD.expires_at AND
   ((TG_TABLE_NAME='content_media' AND EXISTS(SELECT 1 FROM lora_private_previews WHERE media_id=OLD.id)) OR
    (TG_TABLE_NAME='content_events' AND EXISTS(SELECT 1 FROM lora_private_previews WHERE event_id=OLD.id))) THEN
   RAISE EXCEPTION 'private LoRA preview expiry is managed by its owner';
  END IF;
  RETURN NEW;
 END $$`,
	`CREATE TRIGGER lora_private_preview_media_expiry BEFORE UPDATE OF expires_at ON content_media FOR EACH ROW EXECUTE FUNCTION protect_lora_private_preview_expiry()`,
	`CREATE TRIGGER lora_private_preview_event_expiry BEFORE UPDATE OF expires_at ON content_events FOR EACH ROW EXECUTE FUNCTION protect_lora_private_preview_expiry()`,
}}
