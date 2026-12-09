package database

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"ai-access-gateway/internal/testdb"
)

func TestMigration107MiningResumeBackfill(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	if _, err := testdb.DisposableURL(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	run := func(s string) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	run(`CREATE TEMP TABLE quick_generation_mining_leases(resume_ready boolean,resume_mining boolean)`)
	run(`INSERT INTO quick_generation_mining_leases VALUES(true,true),(true,false),(false,true)`)
	for _, q := range miningResumeClaimMigration.statements {
		run(q)
	}
	var total, claimed, mismatches int
	if err := tx.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER(WHERE resume_start_claimed),count(*) FILTER(WHERE resume_start_claimed IS DISTINCT FROM (resume_ready AND resume_mining)) FROM quick_generation_mining_leases`).Scan(&total, &claimed, &mismatches); err != nil || total != 3 || claimed != 1 || mismatches != 0 {
		t.Fatal(total, claimed, mismatches, err)
	}
}
