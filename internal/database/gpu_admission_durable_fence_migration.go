package database

// Staged only. Deploy this schema and all guard consumers together.
var gpuAdmissionDurableFenceMigration = migration{version: 122, name: "gpu_admission_durable_fence", statements: []string{
	`CREATE TABLE gpu_admission_durable_fence (
 singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK(singleton),
 owner_token TEXT NOT NULL CHECK(owner_token ~ '^[a-f0-9]{64}$'),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`,
}}
