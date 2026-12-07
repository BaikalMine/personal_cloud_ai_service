package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

func TestAutoVisionWaitingStopRecoveryUsesReceiptOnlySyntheticIntegration(t *testing.T) {
	f := visionMiningPermitFixture(t)
	applyVisionWorkerTestMigration(t, f.db, "lora_auto_verification_inference_migration.go", "lora_auto_verification_inferences")
	applyVisionWorkerTestMigration(t, f.db, "gpu_mining_preparation_migration.go", "gpu_mining_preparations")
	applyVisionWorkerTestMigration(t, f.db, "auto_vision_waiting_stop_migration.go", "auto_vision_waiting_stops")
	applyVisionWorkerTestMigration(t, f.db, "gpu_admission_durable_fence_migration.go", "gpu_admission_durable_fence")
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
	const workID, leaseID = "synthetic-waiting-stop", "synthetic-waiting-stop-lease"
	const verificationID = 42
	if _, err = f.db.ExecContext(ctx, `INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,ready_until,cancellation_requested) VALUES($1,'primary','lora_auto_verification',$2,$3,'waiting','reserved',now()+interval '1 minute',true)`, workID, fmt.Sprintf("lora-auto-verification:%d", verificationID), f.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ExecContext(ctx, `INSERT INTO quick_generation_mining_leases(id,user_id,miner_id,script_path,process_name,resume_mining,gpu_work_id) VALUES($1,$2,$3,$4,$5,true,$6)`, leaseID, f.user.ID, miner, request.ScriptPath, request.ProcessName, workID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ExecContext(ctx, `INSERT INTO gpu_mining_preparations(work_id,mining_lease_id,permit_id,command_sha256,verification_id,source_sha256) VALUES($1,$2,$3,$4,$5,$6)`, workID, leaseID, p.ID, p.CommandSHA256, verificationID, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	command := mining.FencedCommand{Session: p.InstanceID, Revision: 2, Action: "stop", Miner: request}
	digest, err := mining.DurableStopDigest(command)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ExecContext(ctx, `INSERT INTO auto_vision_waiting_stops(work_id,agent_session,command_revision,command_sha256,state) VALUES($1,$2,$3,$4,'claimed')`, workID, command.Session, command.Revision, digest); err != nil {
		t.Fatal(err)
	}
	var lookups, starts atomic.Int32
	var invalid atomic.Bool
	invalid.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v3/receipt" {
			starts.Add(1)
			http.Error(w, "unexpected send", 500)
			return
		}
		lookups.Add(1)
		hash := digest
		if invalid.Load() {
			hash = strings.Repeat("d", 64)
		}
		_ = json.NewEncoder(w).Encode(mining.DurableStopReceipt{Session: command.Session, Revision: command.Revision, CommandSHA256: hash, State: "stopped"})
	}))
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	a := f.app
	a.store = store.NewWithGPUAdmissionDurableFence(f.db)
	a.mining = mining.NewClient(base, "synthetic-token-000000000000000000000000")
	a.cfg.MiningGPUStartPermitEnabled, a.cfg.MiningFencedCommands, a.cfg.ComfyGPUGuardRequired, a.cfg.OllamaGPUGuardRequired = true, true, true, true
	if err = a.advanceAutoVisionWaitingStop(ctx, f.user.ID, verificationID, workID, store.AutoVerificationInferenceSource{}); err == nil {
		t.Fatal("wrong receipt accepted")
	}
	if err = a.advanceAutoVisionWaitingStop(ctx, f.user.ID, verificationID, workID, store.AutoVerificationInferenceSource{}); err == nil || lookups.Load() != 1 {
		t.Fatal("uncertain admission fence did not block recovery")
	}
	// Synthetic fixture only: real fence recovery requires independent evidence.
	if _, err = f.db.ExecContext(ctx, `DELETE FROM gpu_admission_durable_fence`); err != nil {
		t.Fatal(err)
	}
	invalid.Store(false)
	if err = a.advanceAutoVisionWaitingStop(ctx, f.user.ID, verificationID, workID, store.AutoVerificationInferenceSource{}); err != nil {
		t.Fatal(err)
	}
	if err = a.advanceAutoVisionWaitingStop(ctx, f.user.ID, verificationID, workID, store.AutoVerificationInferenceSource{}); err != nil {
		t.Fatal(err)
	}
	var state string
	if err = f.db.QueryRowContext(ctx, `SELECT state FROM auto_vision_waiting_stops WHERE work_id=$1`, workID).Scan(&state); err != nil || state != "confirmed" || lookups.Load() != 2 || starts.Load() != 0 {
		t.Fatalf("state=%s lookups=%d sends=%d err=%v", state, lookups.Load(), starts.Load(), err)
	}
}
