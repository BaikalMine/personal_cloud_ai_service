package visionfence

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/store"
)

func openSyntheticFenceDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	connect,cancel:=context.WithTimeout(context.Background(),10*time.Second); defer cancel()
	db,err:=database.Open(connect,dsn); if err!=nil { t.Fatal(err) }
	t.Cleanup(func(){ _=db.Close() })
	for _,q:=range []string{`CREATE TABLE IF NOT EXISTS vision_fence_synthetic_resources(id text PRIMARY KEY)`,`CREATE TABLE IF NOT EXISTS vision_fence_synthetic_permits(id text PRIMARY KEY,resource_id text NOT NULL REFERENCES vision_fence_synthetic_resources(id),kind text NOT NULL CHECK(kind IN ('miner_start','vision_dispatch')),token_hash text NOT NULL,state text NOT NULL CHECK(state IN ('reserved','entered')))`,`CREATE UNIQUE INDEX IF NOT EXISTS vision_fence_synthetic_one_active ON vision_fence_synthetic_permits(resource_id) WHERE state IN ('reserved','entered')`} { if _,err=db.Exec(q); err!=nil { t.Fatal(err) } }
	return db
}

func syntheticPermitPair(t *testing.T, db *sql.DB) (Permit,Permit) {
	t.Helper()
	var random [32]byte; if _,err:=rand.Read(random[:]); err!=nil { t.Fatal(err) }
	suffix:=hex.EncodeToString(random[:8]); token:=hex.EncodeToString(random[:]); resource:="synthetic-e2e-"+suffix
	t.Cleanup(func(){
		ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second); defer cancel()
		if _,err:=db.ExecContext(ctx,`DELETE FROM vision_fence_synthetic_permits WHERE resource_id=$1`,resource); err!=nil { t.Error(err) }
		if _,err:=db.ExecContext(ctx,`DELETE FROM vision_fence_synthetic_resources WHERE id=$1`,resource); err!=nil { t.Error(err) }
	})
	return Permit{ResourceID:resource,ID:"synthetic-miner-"+suffix,Token:token,Kind:MinerStart},Permit{ResourceID:resource,ID:"synthetic-vision-"+suffix,Token:token,Kind:VisionDispatch}
}

func postSyntheticPermit(ctx context.Context, endpoint string, p Permit) (int,error) {
	body,err:=json.Marshal(syntheticRequest{ResourceID:p.ResourceID,PermitID:p.ID,Token:p.Token}); if err!=nil { return 0,err }
	req,err:=http.NewRequestWithContext(ctx,http.MethodPost,endpoint,bytes.NewReader(body)); if err!=nil { return 0,err }
	resp,err:=http.DefaultClient.Do(req); if err!=nil { return 0,err }; defer resp.Body.Close()
	_,_=io.Copy(io.Discard,resp.Body); return resp.StatusCode,nil
}

func TestSyntheticEndpointsPermitAndRestartIntegration(t *testing.T) {
	dsn:=os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL"); if dsn=="" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	db:=openSyntheticFenceDB(t,dsn); miner,vision:=syntheticPermitPair(t,db)
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
	gate:=NewSyntheticGate(db)
	var starts,dispatches atomic.Int32
	agent:=httptest.NewServer(SyntheticMinerAgent(gate,func(context.Context) error { starts.Add(1); return nil })); defer agent.Close()
	executor:=httptest.NewServer(SyntheticVisionExecutor(gate,func(context.Context) error { dispatches.Add(1); return nil })); defer executor.Close()
	if err:=gate.Reserve(ctx,miner); err!=nil { t.Fatal(err) }
	wrong:=miner; wrong.Token="0"+wrong.Token[1:]; if wrong.Token==miner.Token { wrong.Token="1"+wrong.Token[1:] }
	if code,err:=postSyntheticPermit(ctx,agent.URL,wrong); err!=nil || code!=http.StatusConflict || starts.Load()!=0 { t.Fatalf("foreign permit status=%d calls=%d err=%v",code,starts.Load(),err) }
	if code,err:=postSyntheticPermit(ctx,executor.URL,miner); err!=nil || code!=http.StatusConflict || dispatches.Load()!=0 { t.Fatalf("wrong kind status=%d calls=%d err=%v",code,dispatches.Load(),err) }
	if code,err:=postSyntheticPermit(ctx,agent.URL,miner); err!=nil || code!=http.StatusNoContent || starts.Load()!=1 { t.Fatalf("miner status=%d calls=%d err=%v",code,starts.Load(),err) }
	restarted:=NewSyntheticGate(db)
	if err:=restarted.Reserve(ctx,vision); !errors.Is(err,ErrDenied) { t.Fatalf("vision admitted while miner held: %v",err) }
	restartedAgent:=httptest.NewServer(SyntheticMinerAgent(restarted,func(context.Context) error { starts.Add(1); return nil })); defer restartedAgent.Close()
	if code,err:=postSyntheticPermit(ctx,restartedAgent.URL,miner); err!=nil || code!=http.StatusConflict || starts.Load()!=1 { t.Fatalf("replayed start status=%d calls=%d err=%v",code,starts.Load(),err) }
}

func TestSyntheticVisionPermitBlocksMinerAfterRestartIntegration(t *testing.T) {
	dsn:=os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL"); if dsn=="" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	db:=openSyntheticFenceDB(t,dsn); miner,vision:=syntheticPermitPair(t,db)
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
	gate:=NewSyntheticGate(db); var starts,dispatches atomic.Int32
	agent:=httptest.NewServer(SyntheticMinerAgent(gate,func(context.Context) error { starts.Add(1); return nil })); defer agent.Close()
	executor:=httptest.NewServer(SyntheticVisionExecutor(gate,func(context.Context) error { dispatches.Add(1); return nil })); defer executor.Close()
	if err:=gate.Reserve(ctx,vision); err!=nil { t.Fatal(err) }
	if code,err:=postSyntheticPermit(ctx,executor.URL,vision); err!=nil || code!=http.StatusNoContent || dispatches.Load()!=1 { t.Fatalf("vision status=%d calls=%d err=%v",code,dispatches.Load(),err) }
	restarted:=NewSyntheticGate(db)
	if err:=restarted.Reserve(ctx,miner); !errors.Is(err,ErrDenied) { t.Fatalf("miner admitted while vision held: %v",err) }
	restartedAgent:=httptest.NewServer(SyntheticMinerAgent(restarted,func(context.Context) error { starts.Add(1); return nil })); defer restartedAgent.Close()
	if code,err:=postSyntheticPermit(ctx,restartedAgent.URL,miner); err!=nil || code!=http.StatusConflict || starts.Load()!=0 { t.Fatalf("miner status=%d calls=%d err=%v",code,starts.Load(),err) }
}

// This reproduces loss of the advisory-lock session with synthetic endpoints.
// Only a uniquely tagged backend created by this test can be terminated.
func TestSyntheticFenceBlocksAfterAdmissionLockLossIntegration(t *testing.T) {
	dsn:=os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL"); if dsn=="" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	parsed,err:=url.Parse(dsn); if err!=nil || (parsed.Scheme!="postgres" && parsed.Scheme!="postgresql") { t.Skip("test requires PostgreSQL URL DSN") }
	tag:=fmt.Sprintf("synthetic_vision_fence_%d",time.Now().UnixNano()); q:=parsed.Query(); q.Set("application_name",tag); parsed.RawQuery=q.Encode()
	db:=openSyntheticFenceDB(t,parsed.String()); miner,vision:=syntheticPermitPair(t,db)
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
	gate:=NewSyntheticGate(db); repo:=store.New(db)
	entered,finish:=make(chan struct{}),make(chan struct{}); var starts,dispatches atomic.Int32
	agent:=httptest.NewServer(SyntheticMinerAgent(gate,func(ctx context.Context) error { starts.Add(1); close(entered); select { case <-finish: return nil; case <-ctx.Done(): return ctx.Err() } })); defer agent.Close()
	executor:=httptest.NewServer(SyntheticVisionExecutor(NewSyntheticGate(db),func(context.Context) error { dispatches.Add(1); return nil })); defer executor.Close()
	done:=make(chan error,1)
	go func(){ done<-repo.WithGPUAdmissionGuard(ctx,func() error { if err:=gate.Reserve(ctx,miner); err!=nil { return err }; code,err:=postSyntheticPermit(ctx,agent.URL,miner); if err!=nil { return err }; if code!=http.StatusNoContent { return fmt.Errorf("synthetic agent HTTP %d",code) }; return nil }) }()
	defer func(){ select { case <-finish: default: close(finish) }; select { case <-done: case <-time.After(2*time.Second): } }()
	select { case <-entered: case err:=<-done: t.Fatalf("guard owner: %v",err); case <-ctx.Done(): t.Fatal(ctx.Err()) }
	rows,err:=db.QueryContext(ctx,`SELECT DISTINCT a.pid FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE a.application_name=$1 AND a.datname=current_database() AND l.locktype='advisory' AND l.granted`,tag); if err!=nil { t.Fatal(err) }
	var pids []int; for rows.Next(){ var pid int; if err=rows.Scan(&pid); err!=nil { rows.Close(); t.Fatal(err) }; pids=append(pids,pid) }; if err=rows.Err(); err!=nil { rows.Close(); t.Fatal(err) }; rows.Close()
	if len(pids)!=1 { t.Fatalf("expected one synthetic owner, got %d",len(pids)) }
	var terminated bool; if err=db.QueryRowContext(ctx,`SELECT pg_terminate_backend($1)`,pids[0]).Scan(&terminated); err!=nil || !terminated { t.Fatalf("terminate synthetic owner: %v",err) }
	var contenderErr error
	for {
		contenderErr=repo.WithGPUAdmissionGuard(ctx,func() error { return NewSyntheticGate(db).Reserve(ctx,vision) })
		if !errors.Is(contenderErr,store.ErrGPUWorkConflict) { break }
		select { case <-ctx.Done(): t.Fatal(ctx.Err()); case <-time.After(20*time.Millisecond): }
	}
	if !errors.Is(contenderErr,ErrDenied) { t.Fatalf("vision admission after lock loss=%v",contenderErr) }
	if code,err:=postSyntheticPermit(ctx,executor.URL,vision); err!=nil || code!=http.StatusConflict || dispatches.Load()!=0 { t.Fatalf("dispatch after lock loss status=%d calls=%d err=%v",code,dispatches.Load(),err) }
	close(finish)
	select { case err:=<-done: if err!=nil { t.Fatalf("owner callback=%v",err) }; case <-ctx.Done(): t.Fatal(ctx.Err()) }
	if err:=NewSyntheticGate(db).Reserve(ctx,vision); !errors.Is(err,ErrDenied) || starts.Load()!=1 || dispatches.Load()!=0 { t.Fatalf("restart admitted vision=%v starts=%d dispatches=%d",err,starts.Load(),dispatches.Load()) }
}
