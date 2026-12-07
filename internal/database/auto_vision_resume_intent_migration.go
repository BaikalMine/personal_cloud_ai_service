package database

// Staged only. Resume must not be enabled until admission, ownership and
// cancellation recovery are deployed and verified together.
var autoVisionResumeIntentMigration = migration{version: 123, name: "auto_vision_resume_intent", statements: []string{
	`CREATE TABLE auto_vision_resume_intents (
	 work_id TEXT PRIMARY KEY REFERENCES auto_vision_waiting_stops(work_id) ON DELETE RESTRICT,
	 permit_id TEXT NOT NULL UNIQUE REFERENCES gpu_executor_permits(id) ON DELETE RESTRICT,
	 agent_session TEXT NOT NULL CHECK(agent_session ~ '^[a-f0-9]{32}$'),
	 command_revision BIGINT NOT NULL CHECK(command_revision>0),
	 command_sha256 TEXT NOT NULL CHECK(command_sha256 ~ '^[a-f0-9]{64}$'),
	 state TEXT NOT NULL CHECK(state IN ('prepared','sent','confirmed')),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	 UNIQUE(agent_session,command_revision)
	)`,
}}
