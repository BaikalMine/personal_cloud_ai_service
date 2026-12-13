package visionfence

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/database"
)

// TEST_AUTO_VERIFICATION_DATABASE_URL must be disposable. No miner, GPU,
// worker or application runtime is started; callbacks only increment counters.
func TestSyntheticDurableFenceRaceAndRestart(t *testing.T) {
	dsn:=os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL"); if dsn=="" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
	db,err:=database.Open(ctx,dsn); if err!=nil { t.Fatal(err) }; t.Cleanup(func(){ _=db.Close() })
	for _,q:=range []string{
		`CREATE TABLE IF NOT EXISTS vision_fence_synthetic_resources(id text PRIMARY KEY)`,
		`CREATE TABLE IF NOT EXISTS vision_fence_synthetic_permits(id text PRIMARY KEY,resource_id text NOT NULL REFERENCES vision_fence_synthetic_resources(id),kind text NOT NULL CHECK(kind IN ('miner_start','vision_dispatch')),token_hash text NOT NULL,state text NOT NULL CHECK(state IN ('reserved','entered')))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS vision_fence_synthetic_one_active ON vision_fence_synthetic_permits(resource_id) WHERE state IN ('reserved','entered')`,
	} { if _,err:=db.ExecContext(ctx,q); err!=nil { t.Fatal(err) } }
	var random [32]byte; if _,err=rand.Read(random[:]); err!=nil { t.Fatal(err) }
	suffix:=hex.EncodeToString(random[:8]); token:=hex.EncodeToString(random[:])
	resource:="synthetic-resource-"+suffix
	t.Cleanup(func(){
		cleanup,cancel:=context.WithTimeout(context.Background(),5*time.Second); defer cancel()
		if _,err:=db.ExecContext(cleanup,`DELETE FROM vision_fence_synthetic_permits WHERE resource_id=$1`,resource); err!=nil { t.Error(err) }
		if _,err:=db.ExecContext(cleanup,`DELETE FROM vision_fence_synthetic_resources WHERE id=$1`,resource); err!=nil { t.Error(err) }
	})
	gate:=NewSyntheticGate(db)
	miner:=Permit{ResourceID:resource,ID:"synthetic-miner-"+suffix,Token:token,Kind:MinerStart}
	vision:=Permit{ResourceID:resource,ID:"synthetic-vision-"+suffix,Token:token,Kind:VisionDispatch}
	if err:=gate.Reserve(ctx,Permit{ResourceID:"primary",ID:miner.ID,Token:token,Kind:MinerStart}); !errors.Is(err,ErrDenied) { t.Fatalf("non-synthetic resource=%v",err) }
	type answer struct { p Permit; err error }; results:=make(chan answer,2); var wg sync.WaitGroup
	for _,p:=range []Permit{miner,vision} { wg.Add(1); go func(p Permit){ defer wg.Done(); results<-answer{p,gate.Reserve(ctx,p)} }(p) }; wg.Wait(); close(results)
	var winner,loser Permit; successes:=0
	for result:=range results { if result.err==nil { winner=result.p; successes++ } else if errors.Is(result.err,ErrDenied) { loser=result.p } else { t.Fatal(result.err) } }
	if successes!=1 || loser.ID=="" { t.Fatalf("reservations=%d",successes) }
	wrong:=winner; wrong.Token=string([]byte("0"))+wrong.Token[1:]; if wrong.Token==winner.Token { wrong.Token="1"+wrong.Token[1:] }
	var calls atomic.Int32
	callback:=func(context.Context) error { calls.Add(1); return errors.New("synthetic unconfirmed outcome") }
	cancelled,stop:=context.WithCancel(ctx); stop()
	if winner.Kind==MinerStart { err=gate.RunMinerStart(cancelled,winner,callback) } else { err=gate.RunVisionDispatch(cancelled,winner,callback) }
	if err==nil || calls.Load()!=0 { t.Fatalf("unavailable permit check invoked callback: %v",err) }
	if winner.Kind==MinerStart { err=gate.RunVisionDispatch(ctx,winner,callback) } else { err=gate.RunMinerStart(ctx,winner,callback) }
	if !errors.Is(err,ErrDenied) || calls.Load()!=0 { t.Fatalf("wrong executor accepted: %v",err) }
	if winner.Kind==MinerStart { err=gate.RunMinerStart(ctx,wrong,callback) } else { err=gate.RunVisionDispatch(ctx,wrong,callback) }
	if !errors.Is(err,ErrDenied) || calls.Load()!=0 { t.Fatalf("foreign token accepted: %v",err) }
	runs:=make(chan error,2)
	for i:=0;i<2;i++ { wg.Add(1); go func(){ defer wg.Done(); if winner.Kind==MinerStart { runs<-gate.RunMinerStart(ctx,winner,callback) } else { runs<-gate.RunVisionDispatch(ctx,winner,callback) } }() }; wg.Wait(); close(runs)
	denied:=0; for err:=range runs { if errors.Is(err,ErrDenied) { denied++ } else if err==nil || err.Error()!="synthetic unconfirmed outcome" { t.Fatalf("run=%v",err) } }
	if calls.Load()!=1 || denied!=1 { t.Fatalf("callbacks=%d denied=%d",calls.Load(),denied) }
	// A new gate models restart. The retained entered permit is still exclusive;
	// no timer or absence of a response may recreate the execution right.
	restarted:=NewSyntheticGate(db)
	if err:=restarted.Reserve(ctx,loser); !errors.Is(err,ErrDenied) { t.Fatalf("opposite executor admitted: %v",err) }
	if err:=restarted.Reserve(ctx,winner); !errors.Is(err,ErrDenied) { t.Fatalf("entered permit reopened: %v",err) }
	if winner.Kind==MinerStart { err=restarted.RunMinerStart(ctx,winner,callback) } else { err=restarted.RunVisionDispatch(ctx,winner,callback) }
	if !errors.Is(err,ErrDenied) || calls.Load()!=1 { t.Fatalf("replayed after restart=%v calls=%d",err,calls.Load()) }
}

func TestSyntheticDurableFenceCrashBeforeSideEffect(t *testing.T) {
	dsn:=os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL"); if dsn=="" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
	db,err:=database.Open(ctx,dsn); if err!=nil { t.Fatal(err) }; t.Cleanup(func(){ _=db.Close() })
	for _,q:=range []string{`CREATE TABLE IF NOT EXISTS vision_fence_synthetic_resources(id text PRIMARY KEY)`,`CREATE TABLE IF NOT EXISTS vision_fence_synthetic_permits(id text PRIMARY KEY,resource_id text NOT NULL REFERENCES vision_fence_synthetic_resources(id),kind text NOT NULL CHECK(kind IN ('miner_start','vision_dispatch')),token_hash text NOT NULL,state text NOT NULL CHECK(state IN ('reserved','entered')))`,`CREATE UNIQUE INDEX IF NOT EXISTS vision_fence_synthetic_one_active ON vision_fence_synthetic_permits(resource_id) WHERE state IN ('reserved','entered')`} { if _,err:=db.ExecContext(ctx,q); err!=nil { t.Fatal(err) } }
	var random [32]byte; if _,err=rand.Read(random[:]); err!=nil { t.Fatal(err) }; suffix:=hex.EncodeToString(random[:8]); token:=hex.EncodeToString(random[:])
	resource:="synthetic-resource-"+suffix
	t.Cleanup(func(){ cleanup,cancel:=context.WithTimeout(context.Background(),5*time.Second); defer cancel(); if _,err:=db.ExecContext(cleanup,`DELETE FROM vision_fence_synthetic_permits WHERE resource_id=$1`,resource); err!=nil { t.Error(err) }; if _,err:=db.ExecContext(cleanup,`DELETE FROM vision_fence_synthetic_resources WHERE id=$1`,resource); err!=nil { t.Error(err) } })
	for _,kind:=range []Kind{MinerStart,VisionDispatch} {
		// Each direction gets its own resource, so neither assertion reuses a permit.
		p:=Permit{ResourceID:resource+"-"+string(kind),ID:"synthetic-"+string(kind)+"-"+suffix,Token:token,Kind:kind}
		t.Cleanup(func(){ cleanup,cancel:=context.WithTimeout(context.Background(),5*time.Second); defer cancel(); if _,err:=db.ExecContext(cleanup,`DELETE FROM vision_fence_synthetic_permits WHERE resource_id=$1`,p.ResourceID); err!=nil { t.Error(err) }; if _,err:=db.ExecContext(cleanup,`DELETE FROM vision_fence_synthetic_resources WHERE id=$1`,p.ResourceID); err!=nil { t.Error(err) } })
		gate:=NewSyntheticGate(db); if err:=gate.Reserve(ctx,p); err!=nil { t.Fatal(err) }
		if err:=gate.enter(ctx,p,kind); err!=nil { t.Fatal(err) }
		restarted:=NewSyntheticGate(db); var calls atomic.Int32; callback:=func(context.Context) error { calls.Add(1); return nil }
		if kind==MinerStart { err=restarted.RunMinerStart(ctx,p,callback) } else { err=restarted.RunVisionDispatch(ctx,p,callback) }
		if !errors.Is(err,ErrDenied) || calls.Load()!=0 { t.Fatalf("replay=%v calls=%d",err,calls.Load()) }
		opposite:=p; opposite.ID+="-opposite"; if kind==MinerStart { opposite.Kind=VisionDispatch } else { opposite.Kind=MinerStart }
		if err:=restarted.Reserve(ctx,opposite); !errors.Is(err,ErrDenied) { t.Fatalf("uncertain permit freed: %v",err) }
	}
}
