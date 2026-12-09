package database

import (
	"context"
	"database/sql"
)

// RequireR5BridgeSchema is used by the separately built rollback binary. It
// never migrates: an incomplete database, different release or damaged claim
// marker is a hard stop, not an invitation to repair schema history.
func RequireR5BridgeSchema(ctx context.Context, db *sql.DB) error {
	if len(migrationCatalog) != 107 || migrationCatalog[105].name != "character_dataset_access" || migrationCatalog[106].name != "ordinary_mining_resume_claim" {
		return ErrRuntimeSchemaMismatch
	}
	if err := RequireCurrentSchema(ctx, db); err != nil {
		return err
	}
	var valid bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attrelid=to_regclass('public.quick_generation_mining_leases') AND a.attname='resume_start_claimed' AND NOT a.attisdropped AND a.attnotnull AND a.atttypid='pg_catalog.bool'::regtype AND pg_catalog.pg_get_expr(d.adbin,d.adrelid)='false')`).Scan(&valid)
	if err != nil || !valid {
		return ErrRuntimeSchemaMismatch
	}
	return nil
}
