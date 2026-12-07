package database

// Unregistered: rollout requires all mining start routes to enforce permits
// and a separately verified physical-stop recovery protocol.
var loraVisionMiningGPUPermitMigration = migration{version: 118, name: "lora_vision_mining_gpu_permit", statements: []string{
	`ALTER TABLE gpu_executor_permits DROP CONSTRAINT gpu_executor_permits_executor_check,
	 ADD CONSTRAINT gpu_executor_permits_executor_check CHECK(executor IN ('comfyui','ollama','vision_mining'))`,
	`ALTER TABLE gpu_executor_permits DROP CONSTRAINT gpu_executor_permits_owned_check,
	 ADD CONSTRAINT gpu_executor_permits_owned_check CHECK(
	 (executor='comfyui' AND owner_id IS NULL AND owner_generation=0 AND owner_token_hash='') OR
	 (executor='ollama' AND work_id IS NULL AND owner_id IS NOT NULL AND owner_generation>0 AND owner_token_hash ~ '^[a-f0-9]{64}$') OR
	 (executor='vision_mining' AND work_id IS NULL AND owner_id IS NULL AND owner_generation=0 AND owner_token_hash=''))`,
	`ALTER TABLE gpu_executor_permits ADD COLUMN vision_mining_command_sha256 TEXT NOT NULL DEFAULT '',
	 ADD CONSTRAINT gpu_executor_permits_vision_mining_command_check CHECK(
	 (executor='vision_mining' AND vision_mining_command_sha256 ~ '^[a-f0-9]{64}$') OR
	 (executor<>'vision_mining' AND vision_mining_command_sha256=''))`,
}}
