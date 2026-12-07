package database

// Unregistered until a durable agent command lookup and coordinated recovery
// exist. Version 113 belongs to Flux input planning.
var loraAutoVisionMiningMigration = migration{version: 114, name: "lora_auto_vision_mining_pause", statements: []string{
	`CREATE TABLE lora_auto_vision_mining_pauses (
	 work_id TEXT PRIMARY KEY REFERENCES gpu_work(id) ON DELETE RESTRICT,
	 user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
	 miner_id BIGINT NOT NULL REFERENCES miners(id) ON DELETE RESTRICT,
	 mining_lease_id TEXT NOT NULL UNIQUE REFERENCES quick_generation_mining_leases(id) ON DELETE RESTRICT,
	 original_running BOOLEAN NOT NULL,
	 command_session TEXT,
	 command_revision BIGINT,
	 state TEXT NOT NULL CHECK(state IN ('prepared','not_required')),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	 CHECK((original_running AND state='prepared' AND command_session IS NOT NULL AND command_session ~ '^[a-f0-9]{32}$' AND command_revision IS NOT NULL AND command_revision>0) OR
	       (NOT original_running AND state='not_required' AND command_session IS NULL AND command_revision IS NULL)),
	 UNIQUE(command_session,command_revision)
	)`,
}}
