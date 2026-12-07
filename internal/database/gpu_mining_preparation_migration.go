package database

// Unregistered: production wiring requires cancellation and recovery of a
// preparation before it may be used for stopping a miner.
var gpuMiningPreparationMigration = migration{version: 120, name: "gpu_mining_preparation", statements: []string{
	`CREATE TABLE gpu_mining_preparations (
	 work_id TEXT PRIMARY KEY REFERENCES gpu_work(id) ON DELETE RESTRICT,
	 mining_lease_id TEXT UNIQUE REFERENCES quick_generation_mining_leases(id) ON DELETE RESTRICT,
	 completed_at TIMESTAMPTZ,
	 CHECK ((mining_lease_id IS NULL) = (completed_at IS NOT NULL)),
	 permit_id TEXT NOT NULL REFERENCES gpu_executor_permits(id) ON DELETE RESTRICT,
	 command_sha256 TEXT NOT NULL CHECK(command_sha256 ~ '^[a-f0-9]{64}$'),
	 verification_id BIGINT,
	 source_sha256 TEXT NOT NULL DEFAULT '',
	 CHECK((verification_id IS NULL AND source_sha256='') OR (verification_id>0 AND source_sha256 ~ '^[a-f0-9]{64}$')),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
}}
