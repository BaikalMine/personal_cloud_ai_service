package store_test

import (
	"context"
	"database/sql"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ai-access-gateway/internal/store"
)

func applyAutoVisionMiningEvidenceTestMigration(t *testing.T, db *sql.DB) {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass('public.lora_auto_vision_mining_evidence') IS NOT NULL`).Scan(&exists); err != nil { t.Fatal(err) }; if exists { return }
	file,err := parser.ParseFile(token.NewFileSet(),filepath.Join("..","database","lora_auto_vision_mining_evidence_migration.go"),nil,0); if err != nil { t.Fatal(err) }
	var statements []string
	ast.Inspect(file,func(n ast.Node) bool { kv,ok:=n.(*ast.KeyValueExpr); if !ok { return true }; key,ok:=kv.Key.(*ast.Ident); if !ok || key.Name!="statements" { return true }; list,ok:=kv.Value.(*ast.CompositeLit); if !ok { t.Fatal("missing statements") }; for _,item:=range list.Elts { literal,ok:=item.(*ast.BasicLit); if !ok || literal.Kind!=token.STRING { t.Fatal("invalid statement") }; value,err:=strconv.Unquote(literal.Value); if err!=nil { t.Fatal(err) }; statements=append(statements,value) }; return false })
	if len(statements)!=1 { t.Fatalf("migration statements=%d",len(statements)) }
	if _,err := db.Exec(statements[0]); err != nil { t.Fatal(err) }
}

func applyAutoVisionBarrierTestMigration(t *testing.T, db *sql.DB) {
	t.Helper()
	file,err:=parser.ParseFile(token.NewFileSet(),filepath.Join("..","database","lora_auto_vision_barrier_migration.go"),nil,0); if err!=nil { t.Fatal(err) }
	var statements []string
	version := 0
	ast.Inspect(file,func(n ast.Node) bool { kv,ok:=n.(*ast.KeyValueExpr); if !ok { return true }; key,ok:=kv.Key.(*ast.Ident); if !ok { return true }; if key.Name=="version" { literal,ok:=kv.Value.(*ast.BasicLit); if !ok || literal.Kind!=token.INT { t.Fatal("invalid migration version") }; version,err=strconv.Atoi(literal.Value); if err!=nil { t.Fatal(err) }; return false }; if key.Name!="statements" { return true }; list,ok:=kv.Value.(*ast.CompositeLit); if !ok { t.Fatal("missing statements") }; for _,item:=range list.Elts { literal,ok:=item.(*ast.BasicLit); if !ok || literal.Kind!=token.STRING { t.Fatal("invalid statement") }; value,err:=strconv.Unquote(literal.Value); if err!=nil { t.Fatal(err) }; statements=append(statements,value) }; return false })
	if version!=117 { t.Fatalf("barrier migration version=%d, want 117",version) }
	var exists bool
	if err:=db.QueryRow(`SELECT to_regclass('public.lora_auto_vision_barrier_intents') IS NOT NULL`).Scan(&exists); err!=nil { t.Fatal(err) }; if exists { return }
	if len(statements)!=1 { t.Fatalf("migration statements=%d",len(statements)) }; if _,err=db.Exec(statements[0]); err!=nil { t.Fatal(err) }
}

func TestAutoVisionBarrierSendRecoveryIntegration(t *testing.T) {
	db:=autoClaimDB(t); applyAutoVisionMiningTestMigration(t,db); applyAutoVisionMiningEvidenceTestMigration(t,db); applyAutoVisionBarrierTestMigration(t,db)
	ctx:=context.Background(); f:=newAutoClaimFixtureWithSubmit(t,db,false)
	if _,err:=db.ExecContext(ctx,`UPDATE users SET pause_mining_for_quick_generation=true WHERE id=$1`,f.userID); err!=nil { t.Fatal(err) }
	minerID,err:=f.repo.CreateMiner(ctx,store.CreateMinerParams{Name:"synthetic",ScriptPath:`C:\synthetic\`+f.workID+`.bat`,ProcessName:"synthetic.exe",IconData:[]byte{},Enabled:true,CreatedByUserID:f.userID}); if err!=nil { t.Fatal(err) }
	p:=store.AutoVisionMiningPause{WorkID:f.workID,LeaseID:"lease-"+f.workID,UserID:f.userID,MinerID:minerID,OriginalRunning:true,CommandSession:f.executor.ID[:32],CommandRevision:2}
	if _,err=f.repo.PrepareAutoVisionMiningPause(ctx,p,"synthetic-lease",f.verificationID,f.source); err!=nil { t.Fatal(err) }
	e:=store.AutoVisionMiningEvidence{InitialSession:p.CommandSession,InitialRevision:1,InitialSHA256:strings.Repeat("a",64),OriginalRunning:true,StopSHA256:strings.Repeat("b",64),BarrierRevision:3,BarrierSHA256:strings.Repeat("c",64)}
	intent,err:=f.repo.PrepareAutoVisionBarrierIntent(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); if err!=nil || intent.State!="prepared" { t.Fatalf("intent=%+v err=%v",intent,err) }
	type answer struct { sent bool; err error }; results:=make(chan answer,2); var wg sync.WaitGroup
	for i:=0;i<2;i++ { wg.Add(1); go func(){ defer wg.Done(); sent,err:=f.repo.ClaimAutoVisionBarrierSend(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); results<-answer{sent,err} }() }; wg.Wait(); close(results)
	sends:=0; for result:=range results { if result.err!=nil { t.Fatal(result.err) }; if result.sent { sends++ } }; if sends!=1 { t.Fatalf("send rights=%d",sends) }
	// A new store instance represents gateway restart; sent is lookup-only.
	restarted:=store.New(db)
	intent,err=restarted.AutoVisionBarrierIntent(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source); if err!=nil || intent.State!="sent" || intent.Evidence!=e { t.Fatalf("restart=%+v err=%v",intent,err) }
	if sent,err:=restarted.ClaimAutoVisionBarrierSend(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); err!=nil || sent { t.Fatalf("replayed send=%v err=%v",sent,err) }
	if err:=restarted.ConfirmAutoVisionBarrier(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); !errors.Is(err,store.ErrGPUWorkConflict) { t.Fatalf("confirmed without evidence=%v",err) }
	changed:=e; changed.BarrierSHA256=strings.Repeat("d",64)
	if _,err:=restarted.ClaimAutoVisionBarrierSend(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,changed); !errors.Is(err,store.ErrGPUWorkConflict) { t.Fatalf("changed command=%v",err) }
	if err:=restarted.RecordAutoVisionMiningEvidence(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); err!=nil { t.Fatal(err) }
	if err:=restarted.ConfirmAutoVisionBarrier(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); err!=nil { t.Fatal(err) }
	if sent,err:=restarted.ClaimAutoVisionBarrierSend(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); err!=nil || sent { t.Fatalf("confirmed replay=%v err=%v",sent,err) }
}

func TestAutoVisionMiningEvidenceFencesIntegration(t *testing.T) {
	db:=autoClaimDB(t); applyAutoVisionMiningTestMigration(t,db); applyAutoVisionMiningEvidenceTestMigration(t,db)
	ctx:=context.Background(); f:=newAutoClaimFixtureWithSubmit(t,db,false)
	if _,err:=db.ExecContext(ctx,`UPDATE users SET pause_mining_for_quick_generation=true WHERE id=$1`,f.userID); err!=nil { t.Fatal(err) }
	minerID,err:=f.repo.CreateMiner(ctx,store.CreateMinerParams{Name:"synthetic",ScriptPath:`C:\synthetic\`+f.workID+`.bat`,ProcessName:"synthetic.exe",IconData:[]byte{},Enabled:true,CreatedByUserID:f.userID}); if err!=nil { t.Fatal(err) }
	p:=store.AutoVisionMiningPause{WorkID:f.workID,LeaseID:"lease-"+f.workID,UserID:f.userID,MinerID:minerID,OriginalRunning:true,CommandSession:f.executor.ID[:32],CommandRevision:2}
	if _,err=f.repo.PrepareAutoVisionMiningPause(ctx,p,"synthetic-lease",f.verificationID,f.source); err!=nil { t.Fatal(err) }
	e:=store.AutoVisionMiningEvidence{InitialSession:p.CommandSession,InitialRevision:1,InitialSHA256:strings.Repeat("a",64),OriginalRunning:true,StopSHA256:strings.Repeat("b",64),BarrierRevision:3,BarrierSHA256:strings.Repeat("c",64)}
	if _,err=f.repo.AutoVisionMiningSource(ctx,f.userID+1,f.verificationID,f.workID,"synthetic-lease",f.source); !errors.Is(err,store.ErrGPUWorkConflict) { t.Fatalf("foreign owner=%v",err) }
	bad:=e; bad.InitialRevision=2
	if err=f.repo.RecordAutoVisionMiningEvidence(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,bad); !errors.Is(err,store.ErrGPUWorkConflict) { t.Fatalf("invalid ordering=%v",err) }
	if err=f.repo.RecordAutoVisionMiningEvidence(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); err!=nil { t.Fatal(err) }
	if err=f.repo.RecordAutoVisionMiningEvidence(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); err!=nil { t.Fatal(err) }
	bad=e; bad.InitialSHA256=strings.Repeat("d",64)
	if err=f.repo.RecordAutoVisionMiningEvidence(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,bad); !errors.Is(err,store.ErrGPUWorkConflict) { t.Fatalf("changed initial=%v",err) }
	e.BarrierRevision=4; e.BarrierSHA256=strings.Repeat("e",64)
	if err=f.repo.RecordAutoVisionMiningEvidence(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); err!=nil { t.Fatal(err) }
	if _,err=db.ExecContext(ctx,`UPDATE users SET can_use_quick_generation=false WHERE id=$1`,f.userID); err!=nil { t.Fatal(err) }
	if err=f.repo.RecordAutoVisionMiningEvidence(ctx,f.userID,f.verificationID,f.workID,"synthetic-lease",f.source,e); !errors.Is(err,store.ErrGPUWorkConflict) { t.Fatalf("revoked owner=%v",err) }
}
