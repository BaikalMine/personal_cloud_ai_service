package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
	"ai-access-gateway/internal/testdb"
)

// A real PostgreSQL lease and HTTP protocols with fake executors; no GPU usage.
func TestCheckpointComparisonRetainsGPUAndResumesMiningIntegration(t *testing.T) {
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		if _, err := testdb.DisposableURL(dsn); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name            string
		guarded, cancel bool
	}{{"admin_pilot_legacy_miner", false, false}, {"permit_backed_miner", true, false}, {"cancel_after_lost_stop", true, true}} {
		t.Run(tc.name, func(t *testing.T) { testCheckpointComparisonMining(t, tc.guarded, tc.cancel) })
	}
}

func testCheckpointComparisonMining(t *testing.T, guarded, cancelAfterStop bool) {
	t.Helper()
	f := gpuDispatchFixture(t)
	applyVisionWorkerTestMigration(t, f.db, "gpu_admission_durable_fence_migration.go", "gpu_admission_durable_fence")
	t.Cleanup(func() { _, _ = f.db.Exec(`DROP TABLE gpu_admission_durable_fence`) })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a := f.app
	a.store = store.NewWithGPUAdmissionDurableFence(f.db)
	a.cfg.MiningFencedCommands = true
	miner := &autoVisionEntryMiner{request: mining.Request{ScriptPath: `C:\fixture\miner.bat`, ProcessName: "fixture.exe"}}
	miner.running.Store(!guarded)
	if _, err := a.store.CreateMiner(ctx, store.CreateMinerParams{Name: "Fixture miner", ScriptPath: miner.request.ScriptPath, ProcessName: miner.request.ProcessName, Enabled: true, Default: true, CreatedByUserID: f.user.ID}); err != nil {
		t.Fatal(err)
	}
	const token = "checkpoint-test-token-never-used-outside-fixture"
	miningAgent, err := miningagent.NewFencedServer(token, miner)
	if err != nil {
		t.Fatal(err)
	}
	var stopPosts, resumePosts, pilotObservations atomic.Int32
	var hideStopReceipt atomic.Bool
	if guarded {
		applyVisionMiningPermitTestMigration(t, f.db)
		applyVisionWorkerTestMigration(t, f.db, "lora_training_mining_stop_migration.go", "lora_training_mining_stops")
		t.Cleanup(func() { _, _ = f.db.Exec(`DROP TABLE lora_training_mining_stops`) })
		if err := miningAgent.EnableGPUStartPermits(a.store); err != nil {
			t.Fatal(err)
		}
		if err := miningAgent.EnableDurableReceipts(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = miningAgent.CloseDurableReceipts() })
		executors := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/healthz":
				writeJSON(w, 200, map[string]any{"service": "inference-worker", "protocol": 2, "ready": true, "owned": true, "ollama_admission": true})
			case "/queue":
				writeJSON(w, 200, map[string]any{"queue_running": []any{}, "queue_pending": []any{}})
			case "/ai-gateway/gpu/status":
				writeJSON(w, 200, map[string]any{"protocol": 1, "enforced": true, "instance_id": strings.Repeat("a", 32)})
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(executors.Close)
		base, _ := url.Parse(executors.URL)
		a.cfg.InferenceWorkerURL, a.cfg.ComfyUIUpstream = base, base
		a.cfg.ComfyGPUGuardToken = strings.Repeat("g", 32)
		a.cfg.ComfyGPUGuardRequired, a.cfg.OllamaGPUGuardRequired, a.cfg.MiningGPUStartPermitEnabled = true, true, true
	}
	handler := miningAgent.Handler()
	miningServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !guarded && r.URL.Path == "/v1/system" {
			pilotObservations.Add(1)
			percent := 0.0
			if miner.running.Load() {
				percent = 100
			}
			writeJSON(w, http.StatusOK, mining.SystemMetrics{GPUAvailable: true, GPUPercent: percent, CollectedAt: time.Now().UTC()})
			return
		}
		if hideStopReceipt.Load() && r.URL.Path == "/v3/receipt" {
			http.Error(w, "receipt temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		if guarded && r.Method == http.MethodPost && r.URL.Path == "/v3/stop" {
			stopPosts.Add(1)
			handler.ServeHTTP(httptest.NewRecorder(), r)
			http.Error(w, "lost stop receipt", http.StatusGatewayTimeout)
			return
		}
		if guarded && !cancelAfterStop && r.Method == http.MethodPost && r.URL.Path == "/v4/start-durable" {
			resumePosts.Add(1)
			handler.ServeHTTP(httptest.NewRecorder(), r)
			http.Error(w, "lost resume receipt", http.StatusGatewayTimeout)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer miningServer.Close()
	miningURL, _ := url.Parse(miningServer.URL)
	a.mining = mining.NewClient(miningURL, token)
	if !guarded {
		t.Setenv("LORA_CHECKPOINT_COMPARISON_ADMIN_PILOT", "1")
		a.systemMonitor = a.mining
		if !a.checkpointComparisonAvailable(&f.user) || a.trainingMiningStopEnabled() {
			t.Fatal("expected the admin pilot without the draft mining-stop path")
		}
	}
	if guarded {
		if err := a.gpuCoordinator.observe(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := a.miningStartWithGPUPermit(ctx, miner.request); err != nil {
			t.Fatal(err)
		}
		miner.starts.Store(0)
	}
	publicID := newRequestID()
	snapshotID := newRequestID()
	manifest := domain.LoraDatasetManifest{Version: 1, Settings: domain.LoraDatasetSettings{
		SaveCheckpoints: true,
	}}
	manifest.Settings.CheckpointCases = []domain.LoraVerificationCase{{Prompt: "Studio portrait", Seed: "42"}, {Prompt: "Studio portrait", Seed: "43"}}
	cipher, hash, err := a.encryptLoraDatasetManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `INSERT INTO lora_dataset_snapshots(id,user_id,name,revision,manifest_cipher,manifest_hash,image_count,size_bytes) VALUES($1,$2,'fixture',1,$3,$4,6,1)`, snapshotID, f.user.ID, cipher, hash); err != nil {
		t.Fatal(err)
	}
	dataset := filepath.Join(a.cfg.MediaSpoolDir, "lora-training", publicID, "dataset.zip")
	if err := os.MkdirAll(filepath.Dir(dataset), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataset, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	var outcome atomic.Int32
	training := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stage := outcome.Load()
		switch r.URL.Path {
		case "/v1/profiles":
			writeJSON(w, http.StatusOK, loratraining.ProfilesResponse{Available: true, Profiles: []loratraining.Profile{{ID: "checkpoint-fixture", Family: "krea2", Ready: true, CheckpointsProtocol: 1, CheckpointComparison: true}}})
		case "/v1/jobs":
			if r.Method != http.MethodPost || miner.running.Load() {
				t.Error("training dispatched before confirmed mining stop")
				http.Error(w, "bad dispatch", 400)
				return
			}
			var spec loratraining.JobSpec
			if err := r.ParseMultipartForm(1 << 20); err != nil || json.Unmarshal([]byte(r.FormValue("spec")), &spec) != nil || spec.GatewayJobID != publicID || !spec.SaveCheckpoints {
				t.Error("training plan did not reach agent")
				http.Error(w, "bad plan", 400)
				return
			}
			if spec.CheckpointComparison == nil || len(spec.CheckpointComparison.Cases) != 2 || spec.CheckpointComparison.Cases[0].Seed != "42" || spec.CheckpointComparison.Cases[1].Seed != "43" {
				t.Error("frozen comparison plan did not reach agent")
				http.Error(w, "bad plan", 400)
				return
			}
			outcome.Store(1)
			writeJSON(w, http.StatusAccepted, loratraining.JobStatus{ID: "checkpoint-fixture", GatewayJobID: publicID, State: "running", Stage: "Comparing checkpoints", Progress: 95})
		case "/v1/activity":
			state := "idle"
			if stage == 1 || stage == 2 {
				state = "busy"
			}
			writeJSON(w, http.StatusOK, loratraining.Activity{ProtocolVersion: 1, State: state})
		case "/v1/jobs/checkpoint-fixture":
			if stage == 2 {
				http.Error(w, "executor reply lost", http.StatusGatewayTimeout)
				return
			}
			status := loratraining.JobStatus{ID: "checkpoint-fixture", GatewayJobID: publicID, State: "running", Stage: "Comparing checkpoints", Progress: 95}
			if stage == 3 {
				status.State, status.Stage, status.Progress = "completed", "Done", 100
			}
			writeJSON(w, http.StatusOK, status)
		default:
			http.NotFound(w, r)
		}
	}))
	defer training.Close()
	trainingURL, _ := url.Parse(training.URL)
	a.loraTraining = loratraining.NewClient(trainingURL, token)
	job, err := a.store.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{
		PublicID: publicID, RequestID: publicID, UserID: f.user.ID, UsernameSnapshot: f.user.Username,
		ProfileID: "checkpoint-fixture", Family: "krea2", BaseModel: "fixture", Name: "Checkpoint fixture", OutputName: "fixture",
		TriggerWord: "fixture", ConceptType: "character", Preset: "quick", Resolution: 512, MaxTrainSteps: 100,
		NetworkDim: 8, NetworkAlpha: 8, LearningRate: 0.0001, Seed: 42, SampleCount: 5, DatasetBytes: 7, DatasetPath: dataset,
		DatasetSnapshotID: snapshotID, DatasetSnapshotHash: hash,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.refreshLoraTrainingJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if guarded {
		if _, err := a.store.ActiveGPUWork(ctx, domain.GPUPrimaryResource); !errors.Is(err, sql.ErrNoRows) || outcome.Load() != 0 || stopPosts.Load() != 1 || miner.running.Load() {
			t.Fatalf("lost stop reply did not prevent dispatch: posts=%d outcome=%d error=%v", stopPosts.Load(), outcome.Load(), err)
		}
		if cancelAfterStop {
			hideStopReceipt.Store(true)
			cancelled, err := a.store.RequestLoraTrainingCancellation(ctx, publicID, f.user.ID, false)
			if err != nil || cancelled.State != domain.LoraTrainingCancelled {
				t.Fatalf("cancel: %s %v", cancelled.State, err)
			}
			if _, err := a.refreshQuickGenerationMiningLeases(ctx); err != nil || miner.running.Load() || miner.starts.Load() != 0 {
				t.Fatalf("mining restarted before stop receipt recovery: %v", err)
			}
			if _, err := a.store.QuickGenerationMiningLeaseByLoraTrainingJobID(ctx, job.ID); err != nil {
				t.Fatalf("cancel discarded the restart obligation: %v", err)
			}
			hideStopReceipt.Store(false)
			if _, err := a.refreshQuickGenerationMiningLeases(ctx); err != nil || !miner.running.Load() || miner.starts.Load() != 1 || stopPosts.Load() != 1 || outcome.Load() != 0 {
				t.Fatalf("cancel did not recover without re-sending or dispatching: %v", err)
			}
			if _, err := a.store.QuickGenerationMiningLeaseByLoraTrainingJobID(ctx, job.ID); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("confirmed restart left a pending lease: %v", err)
			}
			return
		}
		if _, err = a.refreshLoraTrainingJobs(ctx); err != nil {
			t.Fatal(err)
		}
		if stopPosts.Load() != 1 {
			t.Fatal("stop was sent again instead of recovering its receipt")
		}
	}
	if !guarded && pilotObservations.Load() == 0 {
		t.Fatal("checkpoint pilot dispatched without checking the Windows monitor")
	}
	work, err := a.store.ActiveGPUWork(ctx, domain.GPUPrimaryResource)
	if err != nil || work.State != domain.GPUWorkHeld || work.Kind != domain.GPUWorkTraining || work.JobKey != publicID || outcome.Load() != 1 {
		t.Fatalf("training did not reserve GPU: %s %v", work.State, err)
	}
	for _, stage := range []int32{1, 2} {
		outcome.Store(stage)
		_, refreshErr := a.refreshLoraTrainingJobs(ctx)
		if (stage == 2) != (refreshErr != nil) {
			t.Fatalf("unexpected refresh outcome: stage %d: %v", stage, refreshErr)
		}
		active, err := a.store.ActiveGPUWork(ctx, domain.GPUPrimaryResource)
		if err != nil || active.ID != work.ID || miner.running.Load() || miner.starts.Load() != 0 {
			t.Fatalf("GPU or mining lease lost during comparison: %v", err)
		}
	}
	outcome.Store(3)
	if _, err = a.refreshLoraTrainingJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if guarded {
		if _, err := a.store.QuickGenerationMiningLeaseByLoraTrainingJobID(ctx, job.ID); err != nil || !miner.running.Load() || resumePosts.Load() != 1 {
			t.Fatalf("ambiguous resume did not preserve its obligation: %v", err)
		}
		if _, err := a.refreshQuickGenerationMiningLeases(ctx); err != nil || resumePosts.Load() != 1 {
			t.Fatalf("resume receipt recovery retried the start: %v", err)
		}
	} else {
		// The legacy fixture returns Running without the miner identity.
		// Preserve the claim until fresh inventory identifies that exact process.
		lease, err := a.store.QuickGenerationMiningLeaseByLoraTrainingJobID(ctx, job.ID)
		if err != nil || !lease.ResumeStartClaimed || miner.starts.Load() != 1 {
			t.Fatalf("unidentified legacy reply did not preserve the start claim: %v", err)
		}
		if _, err := a.refreshQuickGenerationMiningLeases(ctx); err != nil || miner.starts.Load() != 1 {
			t.Fatalf("observation-only legacy recovery retried the start: %v", err)
		}
	}
	if _, err = a.store.ActiveGPUWork(ctx, domain.GPUPrimaryResource); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("GPU reservation was not released: %v", err)
	}
	if _, err = a.store.QuickGenerationMiningLeaseByLoraTrainingJobID(ctx, job.ID); !errors.Is(err, sql.ErrNoRows) || !miner.running.Load() || miner.starts.Load() != 1 {
		t.Fatalf("mining did not resume exactly once: running=%v starts=%d err=%v", miner.running.Load(), miner.starts.Load(), err)
	}
}
