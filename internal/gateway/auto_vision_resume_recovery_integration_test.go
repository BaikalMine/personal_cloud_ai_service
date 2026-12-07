package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

func TestAutoVisionResumeReceiptRecoveryDoesNotResendSyntheticIntegration(t *testing.T) {
	f := visionMiningPermitFixture(t)
	for _, migration := range []struct{ file, table string }{
		{"lora_auto_verification_inference_migration.go", "lora_auto_verification_inferences"},
		{"gpu_mining_preparation_migration.go", "gpu_mining_preparations"},
		{"auto_vision_waiting_stop_migration.go", "auto_vision_waiting_stops"},
		{"auto_vision_resume_intent_migration.go", "auto_vision_resume_intents"},
	} {
		applyVisionWorkerTestMigration(t, f.db, migration.file, migration.table)
	}
	ctx := context.Background()
	p, request := syntheticVisionMiningPermit(t)
	if err := f.app.store.ReserveVisionMiningPermit(ctx, p); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.app.store.ClaimVisionMiningPermit(ctx, p); err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	if err := f.app.store.ReleaseVisionMiningPermit(ctx, p); err != nil {
		t.Fatal(err)
	}
	miner, err := f.app.store.CreateMiner(ctx, store.CreateMinerParams{Name: "synthetic", ScriptPath: request.ScriptPath, ProcessName: request.ProcessName, Enabled: true, CreatedByUserID: f.user.ID})
	if err != nil {
		t.Fatal(err)
	}
	const workID, leaseID, verificationID = "synthetic-resume-recovery", "synthetic-resume-lease", 42
	if _, err = f.db.ExecContext(ctx, `INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,released_at) VALUES($1,'primary','lora_auto_verification',$2,$3,'released','reserved',now())`, workID, fmt.Sprintf("lora-auto-verification:%d", verificationID), f.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ExecContext(ctx, `INSERT INTO quick_generation_mining_leases(id,user_id,miner_id,script_path,process_name,resume_mining,resume_ready,gpu_work_id) VALUES($1,$2,$3,$4,$5,true,true,$6)`, leaseID, f.user.ID, miner, request.ScriptPath, request.ProcessName, workID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ExecContext(ctx, `INSERT INTO gpu_mining_preparations(work_id,mining_lease_id,permit_id,command_sha256,verification_id,source_sha256) VALUES($1,$2,$3,$4,$5,$6)`, workID, leaseID, p.ID, p.CommandSHA256, verificationID, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	stop := mining.FencedCommand{Session: p.InstanceID, Revision: 2, Action: "stop", Miner: request}
	stopDigest, err := mining.DurableStopDigest(stop)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ExecContext(ctx, `INSERT INTO auto_vision_waiting_stops(work_id,agent_session,command_revision,command_sha256,state) VALUES($1,$2,$3,$4,'confirmed')`, workID, stop.Session, stop.Revision, stopDigest); err != nil {
		t.Fatal(err)
	}
	r, err := f.app.store.GPUResource(ctx, domain.GPUPrimaryResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.app.store.ObserveGPUResource(ctx, r.ID, r.Revision, "idle", "synthetic", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	permit := mining.GPUStartPermit{ID: strings.Repeat("d", 32), InstanceID: p.InstanceID, Token: strings.Repeat("e", 64), CommandSHA256: p.CommandSHA256}
	command := mining.DurableGPUStartCommand{Session: p.InstanceID, Revision: 3, Miner: request, Permit: permit}
	intent, err := f.app.store.PrepareAutoVisionResume(ctx, f.user.ID, verificationID, workID, command)
	if err != nil {
		t.Fatal(err)
	}
	if _, send, err := f.app.store.ClaimAutoVisionResumeSend(ctx, f.user.ID, verificationID, workID, command); err != nil || !send {
		t.Fatalf("claim=%v err=%v", send, err)
	}
	if ok, err := f.app.store.ClaimVisionMiningPermit(ctx, store.VisionMiningPermit{ID: permit.ID, InstanceID: permit.InstanceID, Token: permit.Token, CommandSHA256: permit.CommandSHA256}); err != nil || !ok {
		t.Fatalf("permit=%v err=%v", ok, err)
	}
	var requests, starts atomic.Int32
	if err := f.app.store.CompleteAutoVisionResume(ctx, f.user.ID, workID); err == nil {
		t.Fatal("unconfirmed start released the mining lease")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v3/receipt" {
			starts.Add(1)
			http.Error(w, "unexpected send", 500)
			return
		}
		requests.Add(1)
		_ = json.NewEncoder(w).Encode(mining.DurableStartReceipt{Session: intent.Session, Revision: intent.Revision, CommandSHA256: intent.CommandSHA256, State: "started"})
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	a := f.app
	a.mining = mining.NewClient(base, "synthetic-token-000000000000000000000000")
	a.cfg.MiningGPUStartPermitEnabled = true
	for i := 0; i < 2; i++ {
		if _, err = a.refreshQuickGenerationMiningLeases(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var state string
	if err = f.db.QueryRowContext(ctx, `SELECT state FROM auto_vision_resume_intents WHERE work_id=$1`, workID).Scan(&state); err != nil || state != "confirmed" || requests.Load() != 1 || starts.Load() != 0 {
		t.Fatalf("state=%s lookup=%d starts=%d err=%v", state, requests.Load(), starts.Load(), err)
	}
	if lease, err := a.store.ActiveQuickGenerationMiningLease(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("lease=%+v err=%v", lease, err)
	}
	if err := a.store.CompleteAutoVisionResume(ctx, f.user.ID, workID); err != nil {
		t.Fatal(err)
	}
	if err := a.store.CompleteAutoVisionResume(ctx, f.user.ID+1000, workID); err == nil {
		t.Fatal("foreign owner retired resume")
	}
}
