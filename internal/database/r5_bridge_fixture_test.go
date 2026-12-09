package database

import (
	"ai-access-gateway/internal/testdb"
	"context"
	"database/sql"
	"os"
	"testing"
)

// Only available in the test build; the external-package drill exercises both
// the forward store and a separately compiled copy of the actual bridge store.
func PrepareR5BridgeFixtureForTest(t *testing.T) (*sql.DB, string) {
	t.Helper()
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		u, err := testdb.DisposableURL(dsn)
		if err != nil {
			t.Fatal(err)
		}
		if u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" {
			t.Fatal("R5 bridge drill requires a disposable test_ database at literal 127.0.0.1")
		}
	}
	db, dsn := runtimeTestDatabase(t, false)
	if err := applyMigrationsThroughForTest(context.Background(), db, 106); err != nil {
		t.Fatal(err)
	}
	return db, dsn
}
