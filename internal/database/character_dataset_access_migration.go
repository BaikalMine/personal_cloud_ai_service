package database

var characterDatasetAccessMigration = migration{
	version: 106, name: "character_dataset_access", statements: []string{
		`CREATE TABLE IF NOT EXISTS character_dataset_access (
		 user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		 granted BOOLEAN NOT NULL
		)`,
	},
}
