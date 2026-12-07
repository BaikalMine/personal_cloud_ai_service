package database

// Unregistered until the complete auto-vision stop, acquisition, resume and
// recovery protocol is integrated and verified.
var autoVisionWaitingStopMigration = migration{version: 121, name: "auto_vision_waiting_stop", statements: []string{
	`CREATE TABLE auto_vision_waiting_stops (
	 work_id TEXT PRIMARY KEY REFERENCES gpu_mining_preparations(work_id) ON DELETE RESTRICT,
	 agent_session TEXT NOT NULL CHECK(agent_session ~ '^[a-f0-9]{32}$'),
	 command_revision BIGINT NOT NULL CHECK(command_revision>0),
	 command_sha256 TEXT NOT NULL CHECK(command_sha256 ~ '^[a-f0-9]{64}$'),
	 state TEXT NOT NULL CHECK(state IN ('prepared','claimed','confirmed')),
	 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	 UNIQUE(agent_session,command_revision)
	)`,
}}
