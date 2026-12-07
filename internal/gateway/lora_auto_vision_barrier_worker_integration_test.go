package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

// Called only by the disposable synthetic worker fixture. Neither endpoint
// starts an actual miner or model runtime.
func testAutoVisionBarrierWorkerRecovery(t *testing.T, f *dispatchFixture, ctx context.Context, trainingID,modelID,batchID,generationID,assetID string, eventID,verificationID,verificationRevision int64, workID string, visionCalls *atomic.Int32, missingReceipt bool) {
	t.Helper()
	// The barrier fixture reads unregistered migration 117 directly from its file.
	for _,m:=range []struct{ file,table string }{{"lora_auto_vision_mining_migration.go","lora_auto_vision_mining_pauses"},{"lora_auto_vision_mining_evidence_migration.go","lora_auto_vision_mining_evidence"},{"lora_auto_vision_barrier_migration.go","lora_auto_vision_barrier_intents"}} { applyVisionWorkerTestMigration(t,f.db,m.file,m.table) }
	a:=f.app
	if _,err:=f.db.ExecContext(ctx,`UPDATE users SET pause_mining_for_quick_generation=true WHERE id=$1`,f.user.ID); err!=nil { t.Fatal(err) }
	if _,err:=a.store.FenceAutoVisionRun(ctx,f.user.ID,verificationID,verificationRevision); err!=nil { t.Fatal(err) }
	var mediaID int64
	if err:=f.db.QueryRowContext(ctx,`SELECT id FROM content_media WHERE event_id=$1`,eventID).Scan(&mediaID); err!=nil { t.Fatal(err) }
	sources,err:=a.loadAutoVisionSources(ctx,f.user.ID,trainingID,modelID,batchID,generationID,mediaID,[]string{assetID}); if err!=nil { t.Fatal(err) }; defer sources.clear()
	prepared,err:=a.prepareAutoVisionBinding(f.user.ID,verificationID,sources); if err!=nil { t.Fatal(err) }; defer prepared.clear()
	minerPath,process:=`C:\synthetic\miner.bat`,"synthetic.exe"
	minerID,err:=a.store.CreateMiner(ctx,store.CreateMinerParams{Name:"synthetic",ScriptPath:minerPath,ProcessName:process,IconData:[]byte{},Enabled:true,CreatedByUserID:f.user.ID}); if err!=nil { t.Fatal(err) }
	const auth="synthetic-miner-agent-token-not-production"
	agent,err:=miningagent.NewFencedServer(auth,&fencedTestMiner{}); if err!=nil { t.Fatal(err) }
	if err=agent.EnableDurableReceipts(t.TempDir()); err!=nil { t.Fatal(err) }; defer agent.CloseDurableReceipts()
	var posts atomic.Int32
	handler:=agent.Handler()
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){ if r.Method==http.MethodPost && r.URL.Path=="/v3/observe" { posts.Add(1) }; handler.ServeHTTP(w,r) })); defer server.Close()
	endpoint,_:=url.Parse(server.URL); a.mining=mining.NewClient(endpoint,auth)
	session,err:=a.mining.DurableCommandSession(ctx); if err!=nil { t.Fatal(err) }
	initialRev,err:=a.store.NextMiningCommandRevision(ctx); if err!=nil { t.Fatal(err) }
	miner:=mining.Request{ScriptPath:minerPath,ProcessName:process}
	initial:=mining.FencedCommand{Session:session.Session,Revision:initialRev,Action:"barrier",Miner:miner}
	initialReceipt,err:=a.mining.SendDurableObservation(ctx,initial); if err!=nil || initialReceipt.State!="observed_stopped" { t.Fatalf("initial=%+v error=%v",initialReceipt,err) }
	leaseID:="synthetic-worker-mining-lease"
	t.Cleanup(func(){
		for _,q:=range []string{`DELETE FROM lora_auto_vision_mining_evidence WHERE work_id=$1`,`DELETE FROM lora_auto_vision_barrier_intents WHERE work_id=$1`,`DELETE FROM lora_auto_vision_mining_pauses WHERE work_id=$1`} { if _,err:=f.db.Exec(q,workID); err!=nil { t.Error(err) } }
		if _,err:=f.db.Exec(`DELETE FROM quick_generation_mining_leases WHERE id=$1`,leaseID); err!=nil { t.Error(err) }
	})
	p:=store.AutoVisionMiningPause{WorkID:workID,LeaseID:leaseID,UserID:f.user.ID,MinerID:minerID,OriginalRunning:false}
	if _,err=a.store.PrepareAutoVisionMiningPause(ctx,p,"synthetic-lease",verificationID,prepared.Source); err!=nil { t.Fatal(err) }
	barrierRev,err:=a.store.NextMiningCommandRevision(ctx); if err!=nil { t.Fatal(err) }
	barrier:=mining.FencedCommand{Session:session.Session,Revision:barrierRev,Action:"barrier",Miner:miner}
	digest,err:=mining.DurableObservationDigest(barrier); if err!=nil { t.Fatal(err) }
	e:=store.AutoVisionMiningEvidence{InitialSession:session.Session,InitialRevision:initialRev,InitialSHA256:initialReceipt.CommandSHA256,OriginalRunning:false,BarrierRevision:barrierRev,BarrierSHA256:digest}
	if _,err=a.store.PrepareAutoVisionBarrierIntent(ctx,f.user.ID,verificationID,workID,"synthetic-lease",prepared.Source,e); err!=nil { t.Fatal(err) }
	if sent,err:=a.store.ClaimAutoVisionBarrierSend(ctx,f.user.ID,verificationID,workID,"synthetic-lease",prepared.Source,e); err!=nil || !sent { t.Fatalf("claim=%v err=%v",sent,err) }
	if !missingReceipt { if _,err=a.mining.SendDurableObservation(ctx,barrier); err!=nil { t.Fatal(err) } }
	before:=posts.Load()
	restarted:=&App{store:a.store,contentCipher:a.contentCipher,cfg:a.cfg,promptAssistant:a.promptAssistant,mining:a.mining}
	restarted.gpuCoordinator=&gpuCoordinator{app:restarted}
	for i:=0;i<2;i++ {
		count,err:=restarted.refreshAutoVisionWorker(ctx); if err!=nil || count!=1 { t.Fatalf("worker=%d err=%v",count,err) }
	}
	intent,err:=a.store.AutoVisionBarrierIntent(ctx,f.user.ID,verificationID,workID,"synthetic-lease",prepared.Source)
	want:="confirmed"; if missingReceipt { want="sent" }
	if err!=nil || intent.State!=want || posts.Load()!=before || visionCalls.Load()!=0 { t.Fatalf("intent=%+v posts=%d before=%d vision=%d err=%v",intent,posts.Load(),before,visionCalls.Load(),err) }
	var requests int
	if err:=f.db.QueryRowContext(ctx,`SELECT count(*) FROM gpu_inference_requests WHERE id=$1`,workID).Scan(&requests); err!=nil || requests!=0 { t.Fatalf("inference requests=%d err=%v",requests,err) }
}
