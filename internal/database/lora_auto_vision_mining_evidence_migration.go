package database

// Intentionally unregistered. These observations do not authorize dispatch or
// restart; activation requires coordinated agent, gateway and deletion tests.
var loraAutoVisionMiningEvidenceMigration = migration{version: 115, name: "lora_auto_vision_mining_evidence", statements: []string{
	`CREATE TABLE lora_auto_vision_mining_evidence (
	 work_id TEXT PRIMARY KEY REFERENCES lora_auto_vision_mining_pauses(work_id) ON DELETE RESTRICT,
	 initial_session TEXT NOT NULL CHECK(initial_session ~ '^[a-f0-9]{32}$'),
	 initial_revision BIGINT NOT NULL CHECK(initial_revision>0),
	 initial_sha256 TEXT NOT NULL CHECK(initial_sha256 ~ '^[a-f0-9]{64}$'),
	 original_running BOOLEAN NOT NULL,
	 stop_sha256 TEXT NOT NULL CHECK(stop_sha256='' OR stop_sha256 ~ '^[a-f0-9]{64}$'),
	 barrier_revision BIGINT NOT NULL CHECK(barrier_revision>initial_revision),
	 barrier_sha256 TEXT NOT NULL CHECK(barrier_sha256 ~ '^[a-f0-9]{64}$'),
	 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
}}
