package store_test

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
	"ai-access-gateway/internal/store"
)

// This observational test terminates only the backend it creates, identified
// by a unique application_name. Use a disposable database and no real agent.
func TestGPUAdmissionGuardDisconnectedSessionSynthetic(t *testing.T) {
	dsn:=os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL")
	if dsn=="" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	parsed,err:=url.Parse(dsn)
	if err!=nil || (parsed.Scheme!="postgres" && parsed.Scheme!="postgresql") { t.Skip("test requires a PostgreSQL URL DSN") }
	tag:=fmt.Sprintf("synthetic_guard_%d",time.Now().UnixNano())
	query:=parsed.Query(); query.Set("application_name",tag); parsed.RawQuery=query.Encode()
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
	db,err:=database.Open(ctx,parsed.String()); if err!=nil { t.Fatal(err) }; defer db.Close()
	repo:=store.New(db)
	entered,proceed,ownerDone:=make(chan struct{}),make(chan struct{}),make(chan error,1)
	go func(){ ownerDone<-repo.WithGPUAdmissionGuard(ctx,func() error { close(entered); select { case <-proceed: return nil; case <-ctx.Done(): return ctx.Err() } }) }()
	select { case <-entered: case err:=<-ownerDone: t.Fatalf("owner guard: %v",err); case <-ctx.Done(): t.Fatal(ctx.Err()) }
	defer func(){ select { case <-proceed: default: close(proceed) }; select { case <-ownerDone: case <-time.After(2*time.Second): } }()
	rows,err:=db.QueryContext(ctx,`SELECT DISTINCT a.pid FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE a.application_name=$1 AND a.datname=current_database() AND l.locktype='advisory' AND l.granted`,tag)
	if err!=nil { t.Fatal(err) }
	var pids []int
	for rows.Next() { var pid int; if err=rows.Scan(&pid); err!=nil { rows.Close(); t.Fatal(err) }; pids=append(pids,pid) }
	if err=rows.Err(); err!=nil { rows.Close(); t.Fatal(err) }; rows.Close()
	if len(pids)!=1 || !strings.HasPrefix(tag,"synthetic_guard_") { t.Fatalf("expected exactly one synthetic lock owner, got %d",len(pids)) }
	var terminated bool
	if err=db.QueryRowContext(ctx,`SELECT pg_terminate_backend($1)`,pids[0]).Scan(&terminated); err!=nil || !terminated { t.Fatalf("terminate synthetic backend: %v",err) }
	competitorEntered,releaseCompetitor,competitorDone:=make(chan struct{}),make(chan struct{}),make(chan error,1)
	go func(){
		for {
			err:=repo.WithGPUAdmissionGuard(ctx,func() error { close(competitorEntered); select { case <-releaseCompetitor: return nil; case <-ctx.Done(): return ctx.Err() } })
			if !errors.Is(err,store.ErrGPUWorkConflict) { competitorDone<-err; return }
			select { case <-ctx.Done(): competitorDone<-ctx.Err(); return; case <-time.After(20*time.Millisecond): }
		}
	}()
	defer func(){ select { case <-releaseCompetitor: default: close(releaseCompetitor) }; select { case <-competitorDone: case <-time.After(2*time.Second): } }()
	select { case <-competitorEntered: case err:=<-competitorDone: t.Fatalf("competitor guard: %v",err); case <-ctx.Done(): t.Fatal(ctx.Err()) }
	close(proceed)
	select {
	case err:=<-ownerDone:
		if err==nil { t.Log("observed: disconnected lock owner continued while another gateway held the guard") } else { t.Logf("owner detected disconnect: %v",err) }
	case <-ctx.Done(): t.Fatal(ctx.Err())
	}
}
