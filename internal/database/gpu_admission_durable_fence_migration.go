package database

var gpuAdmissionDurableFenceMigration = migration{version: 123, name: "gpu_admission_durable_fence", statements: []string{
	`CREATE TABLE gpu_admission_durable_fence (
 singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK(singleton),
 owner_token TEXT NOT NULL CHECK(owner_token ~ '^[a-f0-9]{64}$'),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`,
}}
