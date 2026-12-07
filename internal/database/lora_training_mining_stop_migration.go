package database

// Staged with the durable admission and mining-permit protocol.
var loraTrainingMiningStopMigration = migration{version: 124, name: "lora_training_mining_stops", statements: []string{
	`CREATE TABLE lora_training_mining_stops (
	 job_id BIGINT PRIMARY KEY REFERENCES lora_training_jobs(id) ON DELETE RESTRICT,
	 lease_id TEXT NOT NULL UNIQUE REFERENCES quick_generation_mining_leases(id) ON DELETE CASCADE,
	 permit_id TEXT NOT NULL REFERENCES gpu_executor_permits(id) ON DELETE RESTRICT,
	 agent_session TEXT NOT NULL CHECK(agent_session ~ '^[a-f0-9]{32}$'),
	 command_revision BIGINT NOT NULL CHECK(command_revision>0),
	 command_sha256 TEXT NOT NULL CHECK(command_sha256 ~ '^[a-f0-9]{64}$'),
	 confirmed BOOLEAN NOT NULL DEFAULT false
	)`,
	`CREATE TABLE lora_training_mining_resumes (
	 job_id BIGINT PRIMARY KEY REFERENCES lora_training_mining_stops(job_id) ON DELETE CASCADE,
	 permit_id TEXT NOT NULL UNIQUE REFERENCES gpu_executor_permits(id) ON DELETE RESTRICT,
	 agent_session TEXT NOT NULL CHECK(agent_session ~ '^[a-f0-9]{32}$'),
	 command_revision BIGINT NOT NULL CHECK(command_revision>0),
	 command_sha256 TEXT NOT NULL CHECK(command_sha256 ~ '^[a-f0-9]{64}$')
	)`,
}}
