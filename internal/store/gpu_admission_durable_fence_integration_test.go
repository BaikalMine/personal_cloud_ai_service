package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/database"
	"github.com/lib/pq"
)

// Uses a disposable local test_ database and only terminates the uniquely
// tagged PostgreSQL session created by this test. No GPU or agent is involved.
func TestGPUAdmissionDurableFenceDisconnectIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_GPU_ADMISSION_GUARD_DATABASE_URL")
	if dsn == "" { t.Skip("local synthetic TEST_GPU_ADMISSION_GUARD_DATABASE_URL not set") }
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path,"/"),"test_") { t.Fatal("requires disposable local test_ database") }
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second); defer cancel()
	root, err := database.Open(ctx, dsn); if err != nil { t.Fatal(err) }; defer root.Close()
	schema := fmt.Sprintf("gpu_guard_test_%d",time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err = root.ExecContext(ctx, `CREATE SCHEMA `+quoted); err != nil { t.Fatal(err) }
	defer func() { _, _ = root.ExecContext(context.Background(), `DROP SCHEMA `+quoted+` CASCADE`) }()
	tag := fmt.Sprintf("synthetic_gpu_guard_%d",time.Now().UnixNano())
	q := u.Query(); q.Set("search_path",schema); q.Set("application_name",tag); u.RawQuery=q.Encode()
	db, err := database.Open(ctx,u.String()); if err != nil { t.Fatal(err) }; defer db.Close()
	legacy := New(db)
	if err := legacy.WithGPUAdmissionGuard(ctx,func() error { return ErrGPUWorkConflict }); !errors.Is(err,ErrGPUWorkConflict) || errors.Is(err,ErrGPUAdmissionGuardUncertain) { t.Fatal("disabled guard regression",err) }
	if err := legacy.WithGPUAdmissionGuard(ctx,func() error { return GPUAdmissionDefinite(ErrGPUWorkConflict) }); err != ErrGPUWorkConflict { t.Fatal("disabled guard changed callback error",err) }
	if err := legacy.WithGPUAdmissionGuard(ctx,func() error { return nil }); err != nil { t.Fatal("disabled guard required migration",err) }
	repo := NewWithGPUAdmissionDurableFence(db)
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { t.Fatal("admission without durable schema"); return nil }); !errors.Is(err,ErrGPUAdmissionGuardUncertain) { t.Fatal("missing schema did not fail closed",err) }
	applyAutoInputTestMigration(t,db,"gpu_admission_durable_fence_migration.go",122)
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { return nil }); err != nil { t.Fatal("normal admission",err) }
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { return GPUAdmissionDefinite(ErrGPUWorkConflict) }); !errors.Is(err,ErrGPUWorkConflict) || errors.Is(err,ErrGPUAdmissionGuardUncertain) { t.Fatal("definite conflict",err) }
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { return nil }); err != nil { t.Fatal("definite conflict left fence",err) }
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { return ErrGPUWorkConflict }); !errors.Is(err,ErrGPUAdmissionGuardUncertain) { t.Fatal("unmarked conflict assumed safe",err) }
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { t.Fatal("unmarked conflict admitted competitor"); return nil }); !errors.Is(err,ErrGPUWorkConflict) { t.Fatal("unmarked conflict fence",err) }
	if _, err := db.ExecContext(ctx,`DELETE FROM gpu_admission_durable_fence`); err != nil { t.Fatal(err) }
	var count int
	if err := db.QueryRowContext(ctx,`SELECT count(*) FROM gpu_admission_durable_fence`).Scan(&count); err != nil || count != 0 { t.Fatal("normal fence cleanup",count,err) }
	syntheticErr := errors.New("synthetic uncertain external outcome")
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { return syntheticErr }); !errors.Is(err,ErrGPUAdmissionGuardUncertain) || !errors.Is(err,syntheticErr) { t.Fatal("callback failure",err) }
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { t.Fatal("uncertain callback admitted competitor"); return nil }); !errors.Is(err,ErrGPUWorkConflict) { t.Fatal("uncertain fence did not block",err) }
	// Only the synthetic fixture clears a fence, after the mock callback ended.
	if _, err := db.ExecContext(ctx,`DELETE FROM gpu_admission_durable_fence`); err != nil { t.Fatal(err) }
	func() {
		defer func() { if recover() == nil { t.Error("synthetic panic was swallowed") } }()
		_ = repo.WithGPUAdmissionGuard(ctx,func() error { panic("synthetic callback panic") })
	}()
	if err := repo.WithGPUAdmissionGuard(ctx,func() error { t.Fatal("panic admitted competitor"); return nil }); !errors.Is(err,ErrGPUWorkConflict) { t.Fatal("panic fence",err) }
	if _, err := db.ExecContext(ctx,`DELETE FROM gpu_admission_durable_fence`); err != nil { t.Fatal(err) }
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error,1)
	go func() { done <- repo.WithGPUAdmissionGuard(ctx,func() error { close(entered); <-release; return syntheticErr }) }()
	select { case <-entered: case err := <-done: t.Fatal("guard entry",err); case <-ctx.Done(): t.Fatal(ctx.Err()) }
	defer func() { select { case <-release: default: close(release) } }()
	var pid int
	err = root.QueryRowContext(ctx, `SELECT a.pid FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE a.application_name=$1 AND a.datname=current_database() AND l.locktype='advisory' AND l.granted`,tag).Scan(&pid)
	if err != nil { t.Fatal("synthetic lock owner",err) }
	var terminated bool
	if err = root.QueryRowContext(ctx,`SELECT pg_terminate_backend($1)`,pid).Scan(&terminated); err != nil || !terminated { t.Fatal("terminate synthetic owner",terminated,err) }
	for {
		var alive bool
		if err := root.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=$1)`,pid).Scan(&alive); err != nil { t.Fatal(err) }
		if !alive { break }
		select { case <-ctx.Done(): t.Fatal("synthetic backend did not exit",ctx.Err()); case <-time.After(10*time.Millisecond): }
	}
	if err := NewWithGPUAdmissionDurableFence(db).WithGPUAdmissionGuard(ctx,func() error { t.Fatal("disconnected owner admitted competitor"); return nil }); !errors.Is(err,ErrGPUWorkConflict) { t.Fatal("disconnected fence",err) }
	close(release)
	select { case err := <-done: if !errors.Is(err,ErrGPUAdmissionGuardUncertain) || !errors.Is(err,syntheticErr) { t.Fatal("lost owner released uncertain error",err) }; case <-ctx.Done(): t.Fatal(ctx.Err()) }
	if err := NewWithGPUAdmissionDurableFence(db).WithGPUAdmissionGuard(ctx,func() error { t.Fatal("lost outcome admitted competitor"); return nil }); !errors.Is(err,ErrGPUWorkConflict) { t.Fatal("fence lost after callback",err) }
	if err := db.QueryRowContext(ctx,`SELECT count(*) FROM gpu_admission_durable_fence`).Scan(&count); err != nil || count != 1 { t.Fatal("missing durable fence",count,err) }
	if status, err := repo.GPUAdmissionDurableFenceStatus(ctx); err != nil || len(status.OwnerToken) != 64 || status.CreatedAt.IsZero() { t.Fatal("fence inspection",status,err) }
	// Simulated elapsed time and status reads are not evidence that the old
	// process or its external requests are incapable of acting later.
	if _, err := db.ExecContext(ctx,`UPDATE gpu_admission_durable_fence SET created_at=now()-interval '30 days'`); err != nil { t.Fatal(err) }
	for i:=0; i<2; i++ {
		if _, err := repo.GPUAdmissionDurableFenceStatus(ctx); err != nil { t.Fatal("inspection after age",err) }
		if err := NewWithGPUAdmissionDurableFence(db).WithGPUAdmissionGuard(ctx,func() error { t.Fatal("fence expired without proof"); return nil }); !errors.Is(err,ErrGPUWorkConflict) { t.Fatal("aged fence admitted",err) }
	}
	// Test-only cleanup after the prior synthetic callback has already ended.
	if _, err := db.ExecContext(ctx,`DELETE FROM gpu_admission_durable_fence`); err != nil { t.Fatal(err) }
	for _, tc := range []struct { name string; result error; replace bool }{
		{name:"success"},
		{name:"definite",result:GPUAdmissionDefinite(ErrGPUWorkConflict)},
		{name:"replacement-token",replace:true},
	} {
		t.Run(tc.name,func(t *testing.T) {
			entered, release, done := make(chan struct{}),make(chan struct{}),make(chan error,1)
			go func() { done <- repo.WithGPUAdmissionGuard(ctx,func() error { close(entered); <-release; return tc.result }) }()
			select { case <-entered: case err := <-done: t.Fatal("entry",err); case <-ctx.Done(): t.Fatal(ctx.Err()) }
			defer func() { select { case <-release: default: close(release) } }()
			var pid int
			if err := root.QueryRowContext(ctx,`SELECT a.pid FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE a.application_name=$1 AND a.datname=current_database() AND l.locktype='advisory' AND l.granted`,tag).Scan(&pid); err != nil { t.Fatal(err) }
			var terminated bool
			if err := root.QueryRowContext(ctx,`SELECT pg_terminate_backend($1)`,pid).Scan(&terminated); err != nil || !terminated { t.Fatal("terminate synthetic owner",terminated,err) }
			for {
				var alive bool
				if err := root.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=$1)`,pid).Scan(&alive); err != nil { t.Fatal(err) }
				if !alive { break }
				select { case <-ctx.Done(): t.Fatal(ctx.Err()); case <-time.After(10*time.Millisecond): }
			}
			if err := NewWithGPUAdmissionDurableFence(db).WithGPUAdmissionGuard(ctx,func() error { t.Fatal("entered while callback active"); return nil }); !errors.Is(err,ErrGPUWorkConflict) { t.Fatal("active callback fence",err) }
			if tc.replace { if _, err := db.ExecContext(ctx,`UPDATE gpu_admission_durable_fence SET owner_token=repeat('f',64)`); err != nil { t.Fatal(err) } }
			close(release)
			select {
			case err := <-done:
				if tc.replace { if !errors.Is(err,ErrGPUAdmissionGuardUncertain) { t.Fatal("replacement not protected",err) } } else if tc.result == nil { if err != nil { t.Fatal("completed cleanup",err) } } else if !errors.Is(err,ErrGPUWorkConflict) || errors.Is(err,ErrGPUAdmissionGuardUncertain) { t.Fatal("definite cleanup",err) }
			case <-ctx.Done(): t.Fatal(ctx.Err())
			}
			if tc.replace {
				if err := NewWithGPUAdmissionDurableFence(db).WithGPUAdmissionGuard(ctx,func() error { t.Fatal("replacement fence removed"); return nil }); !errors.Is(err,ErrGPUWorkConflict) { t.Fatal("replacement fence",err) }
				if _, err := db.ExecContext(ctx,`DELETE FROM gpu_admission_durable_fence`); err != nil { t.Fatal(err) }
			} else if err := NewWithGPUAdmissionDurableFence(db).WithGPUAdmissionGuard(ctx,func() error { return nil }); err != nil { t.Fatal("completed callback did not unblock competitor",err) }
		})
	}
}
