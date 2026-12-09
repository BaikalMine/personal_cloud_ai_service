package database

// R5 ends at 106. Unregistered later branches using 107 for a different
// feature must reconcile migration numbers before either history is combined.
var miningResumeClaimMigration = migration{version: 107, name: "ordinary_mining_resume_claim", statements: []string{
	`ALTER TABLE quick_generation_mining_leases ADD COLUMN resume_start_claimed boolean NOT NULL DEFAULT false`,
	// Prior binaries could already have sent Start on a ready lease. Do not replay.
	`UPDATE quick_generation_mining_leases SET resume_start_claimed=true WHERE resume_ready AND resume_mining`,
}}
