package database

// Staging only. Not registered and not consumed by any worker.
var loraAutoVisionItemsMigration = migration{version: 110, name: "lora_auto_vision_items", statements: []string{
	`CREATE TABLE lora_auto_vision_sets (
	 verification_id BIGINT PRIMARY KEY REFERENCES lora_auto_verifications(id) ON DELETE CASCADE,
	 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	 batch_id BIGINT NOT NULL REFERENCES generation_batches(id) ON DELETE CASCADE,
	 snapshot_id TEXT NOT NULL, snapshot_sha256 TEXT NOT NULL CHECK(snapshot_sha256 ~ '^[a-f0-9]{64}$'),
	 selection_sha256 TEXT NOT NULL CHECK(selection_sha256 ~ '^[a-f0-9]{64}$'),
	 expected_count INTEGER NOT NULL CHECK(expected_count BETWEEN 1 AND 16),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE lora_auto_vision_items (
	 id TEXT PRIMARY KEY CHECK(id ~ '^[A-Za-z0-9_-]{16,96}$'),
	 verification_id BIGINT NOT NULL REFERENCES lora_auto_vision_sets(verification_id) ON DELETE CASCADE,
	 position INTEGER NOT NULL CHECK(position BETWEEN 1 AND 20),
	 generation_job_public_id TEXT NOT NULL, media_id BIGINT NOT NULL CHECK(media_id>0),
	 media_sha256 TEXT NOT NULL CHECK(media_sha256 ~ '^[a-f0-9]{64}$'),
	 state TEXT NOT NULL DEFAULT 'prepared' CHECK(state='prepared'),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	 UNIQUE(verification_id,position), UNIQUE(verification_id,generation_job_public_id), UNIQUE(verification_id,media_id)
	)`,
	`CREATE TABLE lora_auto_vision_set_assets (
	 verification_id BIGINT NOT NULL REFERENCES lora_auto_vision_sets(verification_id) ON DELETE CASCADE,
	 position INTEGER NOT NULL CHECK(position BETWEEN 0 AND 3), asset_id TEXT NOT NULL,
	 asset_sha256 TEXT NOT NULL CHECK(asset_sha256 ~ '^[a-f0-9]{64}$'),
	 PRIMARY KEY(verification_id,position), UNIQUE(verification_id,asset_id)
	)`,
}}
