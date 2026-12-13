package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/store"
)

// This fixture resets its dedicated database. The miner is a local mock and
// no miner command, GPU worker, or production configuration is started.
func recoveryVerification(t *testing.T, f *dispatchFixture) int64 {
	t.Helper()
	ctx, user := t.Context(), f.user
	training, err := f.app.store.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID:"synthetic-mining-training", RequestID:"synthetic-mining-training", UserID:user.ID, UsernameSnapshot:user.Username, ProfileID:"fixture", Family:"krea2", BaseModel:"fixture", Name:"fixture", OutputName:"fixture", TriggerWord:"fixture", ConceptType:"object", Preset:"quick", Resolution:512, MaxTrainSteps:100, NetworkDim:16, NetworkAlpha:16, LearningRate:0.001, Seed:1, SampleCount:5, DatasetBytes:1, DatasetPath:"synthetic"})
	if err != nil { t.Fatal(err) }
	var verificationID int64
	if err := f.db.QueryRowContext(ctx, `INSERT INTO lora_auto_verifications(training_job_id,user_id,model_id,model_sha256,config_sha256,state) VALUES($1,$2,'synthetic',$3,$3,'running') RETURNING id`, training.ID, user.ID, strings.Repeat("a",64)).Scan(&verificationID); err != nil { t.Fatal(err) }
	return verificationID
}

func TestAutoVisionMiningUncertainFailsClosedIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL")
	if dsn == "" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	t.Setenv("TEST_DATABASE_URL", dsn)
	f := newDispatchFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected synthetic miner call", http.StatusInternalServerError)
	}))
	defer server.Close()
	endpoint, err := url.Parse(server.URL)
	if err != nil { t.Fatal(err) }
	a := f.app
	a.mining = mining.NewClient(endpoint, "synthetic-miner")
	a.cfg.LoraAutoVisionGPUEnabled, a.cfg.ComfyGPUGuardRequired, a.cfg.OllamaGPUGuardRequired, a.cfg.MiningFencedCommands = true, true, true, true
	a.gpuCoordinator = &gpuCoordinator{app:a}
	user := f.user
	user.PauseMiningForQuickGeneration = true
	if _, err := a.gpuCoordinator.admitAutoVision(ctx, 1, "synthetic-work", "synthetic-lease", &user, time.Now()); !errors.Is(err, errAutoVisionGPUDisabled) {
		t.Fatalf("mining policy bypassed: %v", err)
	}
	minerID, err := a.store.CreateMiner(ctx, store.CreateMinerParams{Name:"synthetic miner", ScriptPath:`C:\synthetic\miner.bat`, ProcessName:"synthetic.exe", Enabled:true, Default:true, CreatedByUserID:user.ID})
	if err != nil { t.Fatal(err) }
	workID, token := "synthetic-vision-mining-work", "synthetic-mining-token"
	verificationID := recoveryVerification(t, f)
	if _, err := f.db.ExecContext(ctx, `INSERT INTO gpu_resources(id) VALUES($1) ON CONFLICT(id) DO NOTHING`, domain.GPUPrimaryResource); err != nil { t.Fatal(err) }
	if _, err := f.db.ExecContext(ctx, `INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,lease_token,lease_until) VALUES($1,$2,'lora_auto_verification',$3,$4,'held','preparing_resources',$5,now()+interval '5 minutes')`, workID, domain.GPUPrimaryResource, fmt.Sprintf("lora-auto-verification:%d", verificationID), user.ID, token); err != nil { t.Fatal(err) }
	t.Cleanup(func() {
		// Synthetic rows only, after all safety assertions have completed.
		if _, err := f.db.Exec(`DELETE FROM quick_generation_mining_leases WHERE id=$1 AND gpu_work_id=$2`, "synthetic-mining-lease", workID); err != nil { t.Error(err) }
		if _, err := f.db.Exec(`DELETE FROM gpu_work WHERE id=$1 AND user_id=$2`, workID, user.ID); err != nil { t.Error(err) }
	})
	lease := domain.QuickGenerationMiningLease{ID:"synthetic-mining-lease", UserID:user.ID, MinerID:minerID, ScriptPath:`C:\synthetic\miner.bat`, ProcessName:"synthetic.exe", ResumeMining:true, GPUWorkID:workID}
	if err := a.store.CreateGPUInferenceMiningLease(ctx, lease, token); !errors.Is(err, store.ErrGPUWorkConflict) { t.Fatalf("unimplemented lease accepted: %v", err) }
	// Model a crash in a future preparation path using synthetic records only.
	if _, err := f.db.ExecContext(ctx, `INSERT INTO quick_generation_mining_leases(id,correlation_id,user_id,miner_id,script_path,process_name,resume_mining,gpu_work_id) VALUES($1,'synthetic-correlation-001',$2,$3,$4,$5,true,$6)`, lease.ID, user.ID, minerID, lease.ScriptPath, lease.ProcessName, workID); err != nil { t.Fatal(err) }
	if _, err := f.db.ExecContext(ctx, `UPDATE gpu_work SET state='uncertain',lease_until=now()-interval '1 second' WHERE id=$1`, workID); err != nil { t.Fatal(err) }
	restarted := &App{store:a.store, cfg:a.cfg, mining:a.mining, contentCipher:a.contentCipher}
	restarted.gpuCoordinator = &gpuCoordinator{app:restarted}
	work, err := a.store.GPUWork(ctx, workID)
	if err != nil { t.Fatal(err) }
	if err := restarted.gpuCoordinator.reconcileAutoVisionGPU(ctx, work); err != nil { t.Fatal(err) }
	if _, err := restarted.refreshQuickGenerationMiningLeases(ctx); err != nil { t.Fatal(err) }
	work, err = a.store.GPUWork(ctx, workID)
	if err != nil || work.State != domain.GPUWorkUncertain || work.LeaseToken != token { t.Fatalf("uncertain work=%+v err=%v", work, err) }
	leases, err := a.store.ListQuickGenerationMiningLeases(ctx)
	if err != nil || len(leases) != 1 || leases[0].ID != lease.ID || leases[0].ResumeReady || requests.Load() != 0 { t.Fatalf("leases=%+v miner requests=%d err=%v", leases, requests.Load(), err) }
	if _, err := f.db.ExecContext(ctx, `UPDATE quick_generation_mining_leases SET resume_ready=true WHERE id=$1`, lease.ID); err != nil { t.Fatal(err) }
	if _, err := restarted.refreshQuickGenerationMiningLeases(ctx); err != nil { t.Fatal(err) }
	if restarted.releaseMiningPause(ctx, lease.ID) { t.Fatal("generic release accepted vision lease") }
	leases, err = a.store.ListQuickGenerationMiningLeases(ctx)
	if err != nil || len(leases) != 1 || !leases[0].ResumeReady || requests.Load() != 0 { t.Fatalf("ready vision lease=%+v miner requests=%d err=%v", leases, requests.Load(), err) }
	if _, err := f.db.ExecContext(ctx, `UPDATE gpu_work SET state='released',lease_token='',lease_until=NULL WHERE id=$1`, workID); err != nil { t.Fatal(err) }
	if _, err := restarted.refreshQuickGenerationMiningLeases(ctx); err != nil { t.Fatal(err) }
	if restarted.releaseMiningPause(ctx, lease.ID) || requests.Load() != 0 { t.Fatalf("released vision work resumed miner, requests=%d", requests.Load()) }
}
