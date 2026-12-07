package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

// This fixture resets its dedicated database. Both remote services and all
// images are synthetic; it never starts a GPU process.
func TestAutoVerificationFullChainMockIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set")
	}
	t.Setenv("TEST_DATABASE_URL", dsn)
	f := newDispatchFixture(t)
	applyVisionWorkerTestMigration(t, f.db, "lora_auto_verification_inference_migration.go", "lora_auto_verification_inferences")
	applyVisionWorkerTestMigration(t, f.db, "lora_auto_verification_finalization_migration.go", "lora_auto_verification_finalizations")
	applyPrivatePreviewTestMigration(t, context.Background(), f.db, "lora_auto_eligible_count_migration.go", 112)
	for _, m := range []struct {
		version int
		name    string
	}{{106, "lora_auto_verification_inference"}, {108, "lora_auto_verification_finalization"}} {
		result, err := f.db.Exec(`INSERT INTO schema_migrations(version,name,checksum) VALUES($1,$2,$3) ON CONFLICT(version) DO NOTHING`, m.version, m.name, strings.Repeat("0", 64))
		if err != nil {
			t.Fatal(err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			version := m.version
			t.Cleanup(func() {
				if _, err := f.db.Exec(`DELETE FROM schema_migrations WHERE version=$1`, version); err != nil {
					t.Error(err)
				}
			})
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a := f.app
	a.cfg.LoraAutoBatchWorkerEnabled = true
	assetBytes := datasetTestPNG(t, 256, 256)
	asset, err := a.persistLoraDatasetImage(ctx, f.user.ID, "synthetic.png", bytes.NewReader(assetBytes))
	if err != nil {
		t.Fatal(err)
	}
	manifest := domain.LoraDatasetManifest{Version: 1, Settings: domain.LoraDatasetSettings{TriggerWord: "synthetic", ConceptType: "object"}, Images: []domain.LoraDatasetImage{{ID: "synthetic-image-0001", AssetID: asset.ID}}}
	manifestCipher, snapshotHash, err := a.encryptLoraDatasetManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	snapshotID, trainingID := "full-chain-snapshot-0001", "full-chain-training-0001"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO lora_dataset_snapshots(id,user_id,name,revision,manifest_cipher,manifest_hash,image_count,size_bytes) VALUES($1,$2,'synthetic',1,$3,$4,1,$5)`, snapshotID, f.user.ID, manifestCipher, snapshotHash, len(assetBytes))
	exec(`INSERT INTO lora_dataset_asset_refs(asset_id,snapshot_id) VALUES($1,$2)`, asset.ID, snapshotID)
	plan, err := a.makeLoraAutoVerificationPlan(f.user.ID, trainingID, "synthetic", &loraAutoVerificationRequest{ImageLimit: 10})
	if err != nil {
		t.Fatal(err)
	}
	fixture := loraUsageFixture(t)
	fixture.Provenance.GatewayJobID = trainingID
	p := fixture.Provenance
	training, err := a.store.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: trainingID, RequestID: trainingID, UserID: f.user.ID, UsernameSnapshot: f.user.Username, ProfileID: fixture.ProfileID, Family: fixture.Family, BaseModel: fixture.BaseModel, Name: "synthetic", OutputName: "synthetic", TriggerWord: "synthetic", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 100, DatasetPath: "synthetic", DatasetSnapshotID: snapshotID, DatasetSnapshotHash: snapshotHash, AutoVerification: plan})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.store.UpdateLoraTrainingJob(ctx, training.ID, store.UpdateLoraTrainingJobParams{State: domain.LoraTrainingCompleted, Provenance: p, ArtifactName: p.Artifact.Name, ArtifactBytes: p.Artifact.Bytes}); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE lora_training_jobs SET agent_job_id=$2 WHERE id=$1`, training.ID, fixture.AgentJobID)

	info := compatibilityFixtureObjectInfo(t)
	loader := info["UNETLoader"]
	var options []json.RawMessage
	if err = json.Unmarshal(loader.Input.Required["unet_name"], &options); err != nil || len(options) == 0 {
		t.Fatal("model options", err)
	}
	options[0], _ = json.Marshal([]string{`Krea2\gonzalomoKrea2_v40.safetensors`, `Krea2\krea2TurboFP8_krea2TURBO.safetensors`})
	loader.Input.Required["unet_name"], _ = json.Marshal(options)
	info["UNETLoader"] = loader
	reference, err := loratraining.ArtifactRelativeName(f.user.Username, fixture.Family, fixture.ArtifactName)
	if err != nil {
		t.Fatal(err)
	}
	loader = info["LoraLoader"]
	if err = json.Unmarshal(loader.Input.Required["lora_name"], &options); err != nil || len(options) == 0 {
		t.Fatal("LoRA options", err)
	}
	var names []string
	if err = json.Unmarshal(options[0], &names); err != nil {
		t.Fatal(err)
	}
	options[0], _ = json.Marshal(append(names, reference))
	loader.Input.Required["lora_name"], _ = json.Marshal(options)
	info["LoraLoader"] = loader
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/jobs/"+fixture.AgentJobID+"/inspect" {
			http.Error(w, "unexpected request", 400)
			return
		}
		var req loratraining.ArtifactInspectionRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		response := loratraining.ArtifactInspection{Version: 1, AgentJobID: fixture.AgentJobID, GatewayJobID: trainingID, Owner: f.user.Username, Family: fixture.Family, ProfileSHA256: p.ProfileSHA256, Artifact: p.Artifact, RelativeName: reference, State: "verified", CheckedAt: time.Now()}
		for _, name := range req.Models {
			name, _ = loratraining.ModelRelativeName(name)
			response.Models = append(response.Models, loratraining.ModelInspection{Name: name, State: "compatible", Architecture: "krea2"})
		}
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer agent.Close()
	agentURL, _ := url.Parse(agent.URL)
	a.loraTraining = loratraining.NewClient(agentURL, strings.Repeat("test", 8))
	var posts atomic.Int32
	output := datasetTestPNG(t, 257, 256)
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/object_info":
			_ = json.NewEncoder(w).Encode(info)
		case r.Method == http.MethodPost && r.URL.Path == "/prompt":
			id := fmt.Sprintf("%016x", posts.Add(1))
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt_id": id})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/history/"):
			id := strings.TrimPrefix(r.URL.Path, "/history/")
			_ = json.NewEncoder(w).Encode(map[string]any{id: map[string]any{"status": map[string]any{"completed": true, "status_str": "success"}, "outputs": map[string]any{"1": map[string]any{"images": []any{map[string]any{"filename": id + ".png", "subfolder": "", "type": "output"}}}}}})
		case r.Method == http.MethodGet && r.URL.Path == "/queue":
			_, _ = w.Write([]byte(`{"queue_running":[],"queue_pending":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/view":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(output)
		default:
			http.Error(w, "unexpected request", 404)
		}
	}))
	defer comfy.Close()
	a.cfg.ComfyUIUpstream, _ = url.Parse(comfy.URL)
	if n, err := a.runLoraAutoBatchWorker(ctx); n != 1 || err != nil {
		t.Fatalf("batch worker: %d %v", n, err)
	}
	models, err := a.store.ListAutoVerificationModelPlans(ctx, f.user.ID, trainingID)
	if err != nil || len(models) != 2 {
		t.Fatalf("models=%d error=%v", len(models), err)
	}
	for _, model := range models {
		if model.State != "submitted" || model.ImageCount != 2 {
			t.Fatalf("model plan: %+v", model)
		}
	}
	for i := 0; i < 20; i++ {
		if _, err := a.dispatchGenerationJobs(ctx); err != nil {
			t.Fatal("dispatch:", err)
		}
		if _, err := a.refreshTrackedGenerationStatuses(ctx); err != nil {
			t.Fatal("generation recovery:", err)
		}
		var completed int
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM generation_jobs WHERE user_id=$1 AND state='completed'`, f.user.ID).Scan(&completed); err != nil {
			t.Fatal(err)
		}
		if completed == 4 {
			break
		}
		if i == 19 {
			t.Fatalf("only %d completed generation jobs, %d prompts", completed, posts.Load())
		}
	}
	if posts.Load() != 4 {
		t.Fatalf("Comfy submissions=%d", posts.Load())
	}
	var pairs int
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM lora_verifications v WHERE v.training_job_id=$1 AND (SELECT count(*) FROM lora_verification_members m JOIN generation_jobs j ON j.id=m.job_id WHERE m.batch_id=v.batch_id AND j.state='completed' AND ((m.variant_index=0 AND m.weight='0') OR (m.variant_index=1 AND m.weight='1'))) = 2`, training.ID).Scan(&pairs); err != nil || pairs != 2 {
		t.Fatalf("baseline/LoRA pairs=%d error=%v", pairs, err)
	}

	var calls atomic.Int32
	vision := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
			_ = json.NewEncoder(w).Encode(map[string]any{"service": "inference-worker", "protocol": 2, "ready": true, "owned": true, "ollama_admission": true, "auto_vision": true})
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat" {
			http.Error(w, "unexpected request", 400)
			return
		}
		calls.Add(1)
		content := `{"description":"Synthetic output.","lora_description":"A synthetic concept.","similarities":["similar outline"],"differences":[],"uncertainties":["synthetic fixture"]}`
		_ = json.NewEncoder(w).Encode(map[string]any{"done": true, "done_reason": "stop", "message": map[string]string{"content": content}})
	}))
	defer vision.Close()
	endpoint, _ := url.Parse(vision.URL)
	a.cfg.InferenceWorkerURL = endpoint
	a.promptAssistant = promptassistant.NewClient(endpoint, "synthetic-vision")
	a.cfg.LoraAutoVisionGPUEnabled, a.cfg.LoraAutoVisionWorkerEnabled, a.cfg.ComfyGPUGuardRequired, a.cfg.OllamaGPUGuardRequired, a.cfg.MiningFencedCommands = true, true, true, true, true
	a.gpuCoordinator = &gpuCoordinator{app: a}
	exec(`INSERT INTO gpu_resources(id) VALUES($1) ON CONFLICT(id) DO NOTHING`, domain.GPUPrimaryResource)
	for i := 0; i < 2; i++ {
		candidate, err := a.store.NextAutoVisionCandidate(ctx, 0, "")
		if err != nil {
			t.Fatal("vision candidate:", err)
		}
		verification, _, err := a.store.CreateAutoVerification(ctx, f.user.ID, trainingID, candidate.ModelID, candidate.PlanSHA256)
		if err != nil {
			t.Fatal(err)
		}
		workID := autoVisionWorkID(f.user.ID, verification.ID)
		lease := fmt.Sprintf("synthetic-lease-%d", i)
		exec(`INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,lease_token,lease_until) VALUES($1,$2,'lora_auto_verification',$3,$4,'held','reserved',$5,now()+interval '5 minutes')`, workID, domain.GPUPrimaryResource, fmt.Sprintf("lora-auto-verification:%d", verification.ID), f.user.ID, lease)
		a.loraAutoVisionCursor = autoVisionCursor{}
		if n, err := a.refreshAutoVisionWorker(ctx); n != 1 || err != nil {
			t.Fatalf("vision submit: %d %v", n, err)
		}
		ownerID := sha256.Sum256([]byte("synthetic-owner:" + workID))
		ownerToken := sha256.Sum256([]byte("synthetic-token:" + workID))
		owner := domain.GPUInferenceExecutor{ID: hex.EncodeToString(ownerID[:]), Token: hex.EncodeToString(ownerToken[:]), Generation: 1}
		worker, err := inference.NewOwnedWorker(a.store, a.contentCipher, &visionTestRuntime{owner: owner, endpoint: vision.URL}, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		run, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- worker.RunAutoVisionLoop(run) }()
		_, body, waitErr := inference.NewClient(a.store, a.contentCipher).Wait(ctx, workID, lease)
		clear(body)
		stop()
		loopErr := <-done
		worker.Close()
		if waitErr != nil || !errors.Is(loopErr, context.Canceled) {
			t.Fatalf("vision executor: %v loop=%v", waitErr, loopErr)
		}
		a.loraAutoVisionCursor = autoVisionCursor{}
		if n, err := a.refreshAutoVisionWorker(ctx); n != 1 || err != nil {
			t.Fatalf("vision finalization: %d %v", n, err)
		}
		var state string
		var ciphertext []byte
		if err := f.db.QueryRowContext(ctx, `SELECT state,result_cipher FROM lora_auto_verifications WHERE id=$1`, verification.ID).Scan(&state, &ciphertext); err != nil || state != "needs_review" || len(ciphertext) == 0 || bytes.Contains(ciphertext, []byte("Synthetic output")) {
			t.Fatalf("verification state=%q error=%v", state, err)
		}
		saved, err := a.store.ReadAutoVerificationFinalization(ctx, f.user.ID, verification.ID, workID, lease)
		if err != nil {
			t.Fatal("read finalization:", err)
		}
		result, err := a.decodeAutoVisionFinal(f.user.ID, verification.ID, workID, saved)
		if err != nil || result.Assessment.Description != "Synthetic output." || result.Assessment.LoraDescription != "A synthetic concept." {
			t.Fatalf("final assessment: %+v %v", result, err)
		}
		var bound int
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM lora_verifications v JOIN lora_verification_members m ON m.batch_id=v.batch_id JOIN generation_jobs j ON j.id=m.job_id JOIN content_events e ON e.generation_job_id=j.id JOIN content_media media ON media.event_id=e.id WHERE v.training_job_id=$1 AND v.model_id=$2 AND m.variant_index=1 AND j.public_id=$3 AND media.id=$4 AND e.user_id=$5`, training.ID, candidate.ModelID, result.GenerationJobID, result.MediaID, f.user.ID).Scan(&bound); err != nil || bound != 1 {
			t.Fatalf("result output binding=%d error=%v", bound, err)
		}
		if _, err := a.finalizeAutoVision(ctx, f.user.ID, verification.ID, workID, lease); err != nil {
			t.Fatal("repeat finalization:", err)
		}
		work, err := a.store.GPUWork(ctx, workID)
		if err != nil || work.State != domain.GPUWorkReleased || work.LeaseToken != "" {
			t.Fatalf("vision lease: %+v %v", work, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("vision calls=%d", calls.Load())
	}
}
