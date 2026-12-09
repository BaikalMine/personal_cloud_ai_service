package database

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"
)

func TestMigration107MiningResumeBackfill(t *testing.T) {
	if os.Getenv("R5_MINING_LOCAL_PG_TEST") != "1" {
		t.Skip("enable only for a disposable PostgreSQL cluster on 127.0.0.1:55487")
	}
	db, err := sql.Open("postgres", "host=127.0.0.1 port=55487 dbname=postgres user=postgres sslmode=disable")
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
