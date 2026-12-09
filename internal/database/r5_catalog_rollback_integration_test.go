package database

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/testdb"
	"github.com/lib/pq"
)

// A frozen migration identity from the byte-verified R5 source, not a second
// checksum calculated from the same potentially modified candidate catalog.
const releasedR5Migration106Checksum = "70bef0d37a3b349ae976271b5564b3d3c0ee1410ea5865dbacb6cd3208debf9d"

func TestR5CatalogRollbackRequiresDatabaseRestore(t *testing.T) {
	// Non-parallel: run the unchanged migration/startup gates with R5's exact
	// prefix in this test process; an actual older binary uses that prefix.
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		if _, err := testdb.DisposableURL(dsn); err != nil {
			t.Fatal(err)
		}
	}
	db, dsn := runtimeTestDatabase(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	catalog := migrationCatalog
	defer func() { migrationCatalog = catalog }()
	if len(catalog) != 107 || catalog[105].name != "character_dataset_access" || migrationChecksum(catalog[105]) != releasedR5Migration106Checksum || catalog[106].name != "ordinary_mining_resume_claim" {
		t.Fatal("wrong migration identities")
	}
	migrationCatalog = catalog[:106]
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := RequireCurrentSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	runtimeExec(t, db, `CREATE TABLE r5_restore_witness(note text PRIMARY KEY);INSERT INTO r5_restore_witness VALUES ('before-upgrade')`)
	var source string
	if err := db.QueryRowContext(ctx, "SELECT current_database()").Scan(&source); err != nil {
		t.Fatal(err)
	}
	sourceID := pq.QuoteIdentifier(source)
	snapID := pq.QuoteIdentifier(source + "_snapshot")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	admin, err := Open(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	runtimeExec(t, admin, "CREATE DATABASE "+snapID+" TEMPLATE "+sourceID)
	defer func() {
		if _, err := admin.Exec("DROP DATABASE " + snapID + " WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	}()
	open := func() *sql.DB {
		db, err := Open(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db = open()
	defer db.Close()
	migrationCatalog = catalog
	if err := RequireCurrentSchema(ctx, db); !errors.Is(err, ErrRuntimeSchemaMismatch) {
		t.Fatalf("candidate readiness on old schema: %v", err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := RequireCurrentSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	runtimeExec(t, db, `INSERT INTO r5_restore_witness VALUES ('after-upgrade')`)
	migrationCatalog = catalog[:106]
	if err := RequireCurrentSchema(ctx, db); !errors.Is(err, ErrRuntimeSchemaMismatch) {
		t.Fatalf("R5 readiness on new schema: %v", err)
	}
	if err := Migrate(ctx, db); err == nil || !strings.Contains(err.Error(), "version 107 is newer") {
		t.Fatalf("R5 migration on new schema: %v", err)
	}
	var versions, items int
	var column bool
	check := func(db *sql.DB, n, m int, c bool) {
		t.Helper()
		if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM schema_migrations),(SELECT count(*) FROM r5_restore_witness),EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='quick_generation_mining_leases' AND column_name='resume_start_claimed')`).Scan(&versions, &items, &column); err != nil || versions != n || items != m || column != c {
			t.Fatalf("versions=%d witness=%d column=%t err=%v", versions, items, column, err)
		}
	}
	check(db, 107, 2, true)
	db.Close()
	// Only the test's own disposable database is replaced from its quiescent clone.
	runtimeExec(t, admin, "DROP DATABASE "+sourceID)
	runtimeExec(t, admin, "CREATE DATABASE "+sourceID+" TEMPLATE "+snapID)
	restored := open()
	defer restored.Close()
	check(restored, 106, 1, false)
	if err := RequireCurrentSchema(ctx, restored); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, restored); err != nil {
		t.Fatal(err)
	}
	runtimeExec(t, restored, `INSERT INTO r5_restore_witness VALUES ('R5-write-after-restore')`)
	check(restored, 106, 2, false)
}
