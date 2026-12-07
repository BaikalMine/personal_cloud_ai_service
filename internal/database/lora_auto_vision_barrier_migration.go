package database

// Deliberately unregistered. An intent is not proof of current GPU admission.
var loraAutoVisionBarrierMigration = migration{version: 117, name: "lora_auto_vision_barrier_intent", statements: []string{
	`CREATE TABLE lora_auto_vision_barrier_intents (
	 work_id TEXT PRIMARY KEY REFERENCES lora_auto_vision_mining_pauses(work_id) ON DELETE RESTRICT,
	 initial_session TEXT NOT NULL CHECK(initial_session ~ '^[a-f0-9]{32}$'),
	 initial_revision BIGINT NOT NULL CHECK(initial_revision>0),
	 initial_sha256 TEXT NOT NULL CHECK(initial_sha256 ~ '^[a-f0-9]{64}$'),
	 original_running BOOLEAN NOT NULL,
	 stop_sha256 TEXT NOT NULL CHECK(stop_sha256='' OR stop_sha256 ~ '^[a-f0-9]{64}$'),
	 barrier_revision BIGINT NOT NULL CHECK(barrier_revision>initial_revision),
	 barrier_sha256 TEXT NOT NULL CHECK(barrier_sha256 ~ '^[a-f0-9]{64}$'),
	 state TEXT NOT NULL CHECK(state IN ('prepared','sent','confirmed')),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	 UNIQUE(initial_session,barrier_revision)
	)`,
}}
