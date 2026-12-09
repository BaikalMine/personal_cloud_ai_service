package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/testdb"
	_ "github.com/lib/pq"
)

// A fresh synthetic schema in the explicitly configured disposable test database.
func TestOrdinaryMiningResumePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	source, err := testdb.DisposableURL(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("r5_resume_%d", time.Now().UnixNano())
	if _, err = admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	query := source.Query()
	query.Set("search_path", schema)
	source.RawQuery = query.Encode()
	db, err := sql.Open("postgres", source.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err = db.ExecContext(ctx, `CREATE TABLE quick_generation_mining_leases(id text primary key, correlation_id text not null,prompt_id text,generation_job_id bigint,lora_training_job_id bigint,user_id bigint,miner_id bigint,script_path text,process_name text,resume_mining boolean,created_at timestamptz default now(),resume_ready boolean,gpu_work_id text,executor_permit_id text,executor_owner_id text,executor_generation bigint,resume_start_claimed boolean not null default false)`)
	if err != nil {
		t.Fatal(err)
	}
	s := New(db)
	l := domain.QuickGenerationMiningLease{ID: "a", UserID: 1, MinerID: 1, ScriptPath: "a", ProcessName: "b", ResumeMining: true}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.CreateQuickGenerationMiningLease(ctx, l))
	won, err := s.ClaimMiningResumeStart(ctx, "a")
	must(err)
	if won {
		t.Fatal("claimed before completion")
	}
	must(s.MarkQuickGenerationMiningLeaseReady(ctx, "a"))
	l.ID = "b"
	must(s.CreateQuickGenerationMiningLease(ctx, l))
	won, err = s.ClaimMiningResumeStart(ctx, "a")
	must(err)
	if won {
		t.Fatal("claimed with active sibling")
	}
	_, _, err = s.CompleteSharedMiningPause(ctx, "b")
	must(err)
	_, _, err = s.CompleteSharedMiningPause(ctx, "a")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unexpected delete: %v", err)
	}
	var wg sync.WaitGroup
	winners := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			won, e := New(db).ClaimMiningResumeStart(ctx, "a")
			if e != nil {
				t.Error(e)
			}
			winners <- won
		}()
	}
	wg.Wait()
	close(winners)
	count := 0
	for w := range winners {
		if w {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("winners=%d", count)
	}
	persisted, err := New(db).ActiveQuickGenerationMiningLease(ctx)
	must(err)
	if !persisted.ResumeStartClaimed {
		t.Fatal("claim not durable")
	}
	if e := s.CreateQuickGenerationMiningLease(ctx, l); !errors.Is(e, ErrGPUWorkConflict) {
		t.Fatal(e)
	}
	_, _, err = s.DeleteQuickGenerationMiningLease(ctx, "a")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("ambiguous removal: %v", err)
	}
	_, _, err = s.CompleteConfirmedMiningResume(ctx, "a", false)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stale observation: %v", err)
	}
	_, _, err = s.CompleteConfirmedMiningResume(ctx, "a", true)
	must(err)
	must(s.CreateQuickGenerationMiningLease(ctx, l))
}
