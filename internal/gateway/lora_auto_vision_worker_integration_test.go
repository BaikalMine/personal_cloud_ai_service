package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/modelruntime"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

type visionTestRuntime struct {
	owner    domain.GPUInferenceExecutor
	endpoint string
}

func (r *visionTestRuntime) Advance(context.Context) (domain.GPUInferenceExecutor, error) {
	return r.owner, nil
}
func (*visionTestRuntime) Close() error { return nil }
func (r *visionTestRuntime) Execute(ctx context.Context, body []byte) (modelruntime.Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return modelruntime.Result{Stopped: true}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return modelruntime.Result{Dispatched: true, Stopped: true}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return modelruntime.Result{Status: resp.StatusCode, Body: data, Dispatched: true, Stopped: true}, err
}

func applyVisionWorkerTestMigration(t *testing.T, db *sql.DB, filename, relation string) {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, "public."+relation).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		return
	}
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "database", filename), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var statements []string
	ast.Inspect(file, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "statements" {
			return true
		}
		list, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			t.Fatal("missing migration statements")
		}
		for _, item := range list.Elts {
			literal, ok := item.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				t.Fatal("invalid migration statement")
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			statements = append(statements, value)
		}
		return false
	})
	if len(statements) == 0 {
		t.Fatal("empty migration")
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// The dedicated disposable database is reset by newDispatchFixture. The
// runtime and images are synthetic and no native model or GPU is started.
func TestAutoVisionGatewayWorkerRestartMockIntegration(t *testing.T) {
	testAutoVisionGatewayWorkerRestart(t, false, false, false, false)
}

func TestAutoVisionGatewayInvalidTerminalRestartMockIntegration(t *testing.T) {
	testAutoVisionGatewayWorkerRestart(t, true, false, false, false)
}

func TestAutoVisionGatewayBarrierWorkerRecoveryMockIntegration(t *testing.T) {
	testAutoVisionGatewayWorkerRestart(t, false, true, false, false)
}

func TestAutoVisionGatewayBarrierUnknownWorkerRecoveryMockIntegration(t *testing.T) {
	testAutoVisionGatewayWorkerRestart(t, false, true, true, false)
}

func TestAutoVisionWorkerMiningPauseEntrySyntheticIntegration(t *testing.T) {
	testAutoVisionGatewayWorkerRestart(t, false, false, false, true)
}

func testAutoVisionGatewayWorkerRestart(t *testing.T, invalid, miningRecovery, missingReceipt, miningEntry bool) {
	dsn := os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set")
	}
	t.Setenv("TEST_DATABASE_URL", dsn)
	f := newDispatchFixture(t)
	applyVisionWorkerTestMigration(t, f.db, "lora_auto_verification_inference_migration.go", "lora_auto_verification_inferences")
	applyVisionWorkerTestMigration(t, f.db, "lora_auto_verification_finalization_migration.go", "lora_auto_verification_finalizations")
	// Record only the two synthetic migration markers for this disposable test;
	// cleanup leaves pre-existing coordinated migration records untouched.
	for _, migration := range []struct {
		version int
		name    string
	}{{106, "lora_auto_verification_inference"}, {108, "lora_auto_verification_finalization"}} {
		result, err := f.db.Exec(`INSERT INTO schema_migrations(version,name,checksum) VALUES($1,$2,$3) ON CONFLICT(version) DO NOTHING`, migration.version, migration.name, strings.Repeat("0", 64))
		if err != nil {
			t.Fatal(err)
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			t.Fatal(err)
		}
		if inserted == 1 {
			version := migration.version
			t.Cleanup(func() {
				if _, err := f.db.Exec(`DELETE FROM schema_migrations WHERE version=$1`, version); err != nil {
					t.Error(err)
				}
			})
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a := f.app
	a.cfg.LoraAutoVisionGPUEnabled, a.cfg.LoraAutoVisionWorkerEnabled, a.cfg.ComfyGPUGuardRequired, a.cfg.OllamaGPUGuardRequired, a.cfg.MiningFencedCommands = true, true, true, true, true
	a.gpuCoordinator = &gpuCoordinator{app: a}
	runMaintenanceCycle := func(app *App) (int64, error) {
		for _, spec := range app.maintenanceWorkerSpecs() {
			if spec.Key == "lora_auto_vision" {
				return spec.Run(ctx)
			}
		}
		return 0, errors.New("vision maintenance worker missing")
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
			_ = json.NewEncoder(w).Encode(map[string]any{"service": "inference-worker", "protocol": 2, "ready": true, "owned": true, "ollama_admission": true, "auto_vision": true})
			return
		}
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat" {
			http.Error(w, "unexpected fixture request", 400)
			return
		}
		content := `{"description":"Synthetic output.","lora_description":"A synthetic concept.","similarities":["similar outline"],"differences":[],"uncertainties":["synthetic fixture"]}`
		if invalid {
			content = `{"description":"missing required assessment fields"}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"done": true, "done_reason": "stop", "message": map[string]string{"content": content}})
	}))
	defer server.Close()
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.InferenceWorkerURL = endpoint
	a.promptAssistant = promptassistant.NewClient(endpoint, "synthetic-vision")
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
	snapshotID, trainingID := "synthetic-snapshot-0001", "synthetic-training-0001"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO lora_dataset_snapshots(id,user_id,name,revision,manifest_cipher,manifest_hash,image_count,size_bytes) VALUES($1,$2,'synthetic',1,$3,$4,1,$5)`, snapshotID, f.user.ID, manifestCipher, snapshotHash, len(assetBytes))
	exec(`INSERT INTO lora_dataset_asset_refs(asset_id,snapshot_id) VALUES($1,$2)`, asset.ID, snapshotID)
	autoPlan, err := a.makeLoraAutoVerificationPlan(f.user.ID, trainingID, "synthetic", &loraAutoVerificationRequest{ImageLimit: 10})
	if err != nil {
		t.Fatal(err)
	}
	fixture := loraUsageFixture(t)
	fixture.Provenance.GatewayJobID = trainingID
	training, err := a.store.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: trainingID, RequestID: trainingID, UserID: f.user.ID, UsernameSnapshot: f.user.Username, ProfileID: fixture.ProfileID, Family: fixture.Family, BaseModel: fixture.BaseModel, Name: "synthetic", OutputName: "synthetic", TriggerWord: "synthetic", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 100, DatasetPath: "synthetic", DatasetSnapshotID: snapshotID, DatasetSnapshotHash: snapshotHash, AutoVerification: autoPlan})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.UpdateLoraTrainingJob(ctx, training.ID, store.UpdateLoraTrainingJobParams{State: domain.LoraTrainingCompleted, Provenance: fixture.Provenance, ArtifactName: fixture.Provenance.Artifact.Name, ArtifactBytes: fixture.Provenance.Artifact.Bytes}); err != nil {
		t.Fatal(err)
	}
	modelID, batchPublic, requestID := "synthetic-model", "synthetic-batch-0001", "synthetic-request-0001"
	modelHash := sha256.Sum256([]byte(modelID))
	digest := strings.Repeat("c", 64)
	exec(`INSERT INTO lora_auto_verification_model_plans(training_job_id,model_sha256,model_id,plan_cipher,plan_sha256,request_id,batch_id,image_count,state) VALUES($1,$2,$3,$4,$5,$6,$7,2,'submitted')`, training.ID, hex.EncodeToString(modelHash[:]), modelID, []byte("synthetic"), digest, requestID, batchPublic)
	var batchID int64
	if err := f.db.QueryRowContext(ctx, `INSERT INTO generation_batches(public_id,user_id,request_id,template_id,workflow_id,model_name,experiment_mode,total_count) VALUES($1,$2,$3,'text-to-image','fixture','fixture','lora_verification',2) RETURNING id`, batchPublic, f.user.ID, requestID).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	provenance, _ := json.Marshal(fixture.Provenance)
	exec(`INSERT INTO lora_verifications(batch_id,user_id,training_job_id,training_public_id,training_name,family,profile_sha256,artifact_name,artifact_bytes,artifact_sha256,training_provenance,dataset_snapshot_id,dataset_snapshot_hash,model_id,request_sha256,plan_cipher) VALUES($1,$2,$3,$4,'synthetic','krea2',$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, batchID, f.user.ID, training.ID, trainingID, fixture.Provenance.ProfileSHA256, fixture.Provenance.Artifact.Name, fixture.Provenance.Artifact.Bytes, fixture.Provenance.Artifact.SHA256, provenance, snapshotID, snapshotHash, modelID, digest, []byte("synthetic"))
	var baseline, generated int64
	baselineID, generatedID := "synthetic-baseline-0001", "synthetic-generated-0001"
	if err := f.db.QueryRowContext(ctx, `INSERT INTO generation_jobs(public_id,user_id,request_id,batch_id,batch_position,state,template_id) VALUES($1,$2,$1,$3,1,'completed','text-to-image') RETURNING id`, baselineID, f.user.ID, batchID).Scan(&baseline); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRowContext(ctx, `INSERT INTO generation_jobs(public_id,user_id,request_id,batch_id,batch_position,state,template_id) VALUES($1,$2,$1,$3,2,'completed','text-to-image') RETURNING id`, generatedID, f.user.ID, batchID).Scan(&generated); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO lora_verification_members(batch_id,position,job_id,job_public_id,case_index,variant_index,seed,weight) VALUES($1,1,$2,$3,0,0,42,'0'),($1,2,$4,$5,0,1,42,'1')`, batchID, baseline, baselineID, generated, generatedID)
	outputBytes := datasetTestPNG(t, 257, 256)
	outputHash := sha256.Sum256(outputBytes)
	outputCipher, err := a.contentCipher.EncryptBytes(outputBytes)
	if err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := f.db.QueryRowContext(ctx, `INSERT INTO content_events(user_id,service,kind,prompt_cipher,response_cipher,metadata_cipher,generation_job_id) VALUES($1,'comfyui','comfyui_prompt',$2,$2,$2,$3) RETURNING id`, f.user.ID, []byte("synthetic"), generated).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO content_media(event_id,media_type,mime_type,original_name,payload_cipher,size_bytes,content_hash) VALUES($1,'image','image/png','synthetic.png',$2,$3,$4)`, eventID, outputCipher, len(outputBytes), hex.EncodeToString(outputHash[:]))
	verification, _, err := a.store.CreateAutoVerification(ctx, f.user.ID, trainingID, modelID, digest)
	if err != nil {
		t.Fatal(err)
	}
	workID := autoVisionWorkID(f.user.ID, verification.ID)
	exec(`INSERT INTO gpu_resources(id) VALUES($1) ON CONFLICT(id) DO NOTHING`, domain.GPUPrimaryResource)
	workLease := "synthetic-lease"
	var entryMiner *autoVisionEntryMiner
	if miningEntry {
		entryMiner = setupAutoVisionWorkerMiningEntry(t, f, ctx)
	} else {
		exec(`INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,lease_token,lease_until) VALUES($1,$2,'lora_auto_verification',$3,$4,'held','reserved','synthetic-lease',now()+interval '5 minutes')`, workID, domain.GPUPrimaryResource, fmt.Sprintf("lora-auto-verification:%d", verification.ID), f.user.ID)
	}
	if miningRecovery {
		testAutoVisionBarrierWorkerRecovery(t, f, ctx, trainingID, modelID, batchPublic, generatedID, asset.ID, eventID, verification.ID, verification.Revision, workID, &calls, missingReceipt)
		return
	}
	if count, err := runMaintenanceCycle(a); count != 1 || err != nil {
		t.Fatalf("first cycle=%d error=%v", count, err)
	}
	if miningEntry {
		work, err := a.store.GPUWork(ctx, workID)
		if err != nil || work.State != domain.GPUWorkHeld || work.LeaseToken == "" {
			var details string
			_ = f.db.QueryRowContext(ctx, `SELECT concat('prep=',(SELECT count(*) FROM gpu_mining_preparations),' stop=',(SELECT count(*) FROM auto_vision_waiting_stops),' active=',(SELECT count(*) FROM gpu_executor_permits WHERE state IN ('reserved','running')),' guard=',(SELECT count(*) FROM gpu_admission_durable_fence))`).Scan(&details)
			t.Fatalf("prepared GPU work=%+v err=%v %s", work, err, details)
		}
		workLease = work.LeaseToken
		var stopState, permitState string
		if err := f.db.QueryRowContext(ctx, `SELECT s.state,p.state FROM auto_vision_waiting_stops s JOIN gpu_mining_preparations x ON x.work_id=s.work_id JOIN gpu_executor_permits p ON p.id=x.permit_id WHERE s.work_id=$1`, workID).Scan(&stopState, &permitState); err != nil || stopState != "confirmed" || permitState != "closed" {
			t.Fatalf("stop=%s permit=%s err=%v", stopState, permitState, err)
		}
		exec(`UPDATE gpu_work SET lease_until=now()+interval '20 seconds' WHERE id=$1`, workID)
		if count, err := a.refreshManagedGPUWork(ctx); err != nil || count != 1 {
			t.Fatalf("inference heartbeat count=%d err=%v", count, err)
		}
		var extended bool
		if err := f.db.QueryRowContext(ctx, `SELECT lease_until>now()+interval '1 minute' FROM gpu_work WHERE id=$1`, workID).Scan(&extended); err != nil || !extended {
			t.Fatalf("heartbeat extended=%v err=%v", extended, err)
		}
	}
	// A replacement gateway recovers the same durable request instead of sending it again.
	restarted := &App{store: a.store, contentCipher: a.contentCipher, cfg: a.cfg, promptAssistant: a.promptAssistant}
	restarted.gpuCoordinator = &gpuCoordinator{app: restarted}
	if count, err := runMaintenanceCycle(restarted); count != 1 || err != nil {
		t.Fatalf("restart cycle=%d error=%v", count, err)
	}
	var requests int
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM gpu_inference_requests WHERE id=$1`, workID).Scan(&requests); err != nil || requests != 1 || calls.Load() != 0 {
		t.Fatalf("requests=%d calls=%d error=%v", requests, calls.Load(), err)
	}
	ownerID := sha256.Sum256([]byte("synthetic-owner:" + workID))
	ownerToken := sha256.Sum256([]byte("synthetic-token:" + workID))
	owner := domain.GPUInferenceExecutor{ID: hex.EncodeToString(ownerID[:]), Token: hex.EncodeToString(ownerToken[:]), Generation: 1}
	worker, err := inference.NewOwnedWorker(a.store, a.contentCipher, &visionTestRuntime{owner: owner, endpoint: server.URL}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	executorCtx, stopExecutor := context.WithCancel(ctx)
	executorDone := make(chan error, 1)
	go func() { executorDone <- worker.RunAutoVisionLoop(executorCtx) }()
	client := inference.NewClient(a.store, a.contentCipher)
	if _, body, err := client.Wait(ctx, workID, workLease); err != nil {
		stopExecutor()
		t.Fatal(err)
	} else {
		clear(body)
	}
	stopExecutor()
	if err := <-executorDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("executor loop error=%v", err)
	}
	exec(`UPDATE gpu_work SET state='uncertain',lease_until=now()-interval '1 second' WHERE id=$1`, workID)
	if invalid {
		// Simulate a crash after durable failure but before GPU release.
		restarted.gpuCoordinator = nil
		if _, err := restarted.finalizeAutoVision(ctx, f.user.ID, verification.ID, workID, "synthetic-lease"); !errors.Is(err, errAutoVisionSource) {
			t.Fatalf("invalid finalization=%v", err)
		}
		var state string
		if err := f.db.QueryRowContext(ctx, `SELECT state FROM lora_auto_verifications WHERE id=$1`, verification.ID).Scan(&state); err != nil || state != "failed" {
			t.Fatalf("failure state=%q error=%v", state, err)
		}
		work, err := a.store.GPUWork(ctx, workID)
		if err != nil || work.State != domain.GPUWorkHeld || work.LeaseToken == "" {
			t.Fatalf("failure lease=%+v error=%v", work, err)
		}
		restarted.gpuCoordinator = &gpuCoordinator{app: restarted}
		if count, err := restarted.refreshManagedGPUWork(ctx); count != 1 || err != nil {
			t.Fatalf("failure recovery=%d error=%v", count, err)
		}
		work, err = a.store.GPUWork(ctx, workID)
		if err != nil || work.State != domain.GPUWorkReleased || work.LeaseToken != "" || calls.Load() != 1 {
			t.Fatalf("failure release=%+v calls=%d error=%v", work, calls.Load(), err)
		}
		return
	}
	if miningEntry {
		restarted.gpuCoordinator = nil
		if _, err := restarted.finalizeAutoVision(ctx, f.user.ID, verification.ID, workID, workLease); err != nil {
			t.Fatal(err)
		}
		// Model a crash after terminal finalization but before GPU release.
		exec(`UPDATE gpu_work SET state='uncertain',lease_token=$2,lease_until=now()-interval '1 second',released_at=NULL WHERE id=$1`, workID, workLease)
		restarted.gpuCoordinator = &gpuCoordinator{app: restarted}
		if count, err := restarted.refreshManagedGPUWork(ctx); count != 1 || err != nil {
			t.Fatalf("terminal recovery=%d err=%v", count, err)
		}
	} else if count, err := runMaintenanceCycle(restarted); count != 1 || err != nil {
		t.Fatalf("final cycle=%d error=%v", count, err)
	}
	var state string
	var resultCipher []byte
	if err := f.db.QueryRowContext(ctx, `SELECT state,result_cipher FROM lora_auto_verifications WHERE id=$1`, verification.ID).Scan(&state, &resultCipher); err != nil || state != "needs_review" || len(resultCipher) == 0 || bytes.Contains(resultCipher, []byte("Synthetic output")) {
		t.Fatalf("state=%q error=%v", state, err)
	}
	work, err := a.store.GPUWork(ctx, workID)
	if err != nil || work.State != domain.GPUWorkReleased || work.LeaseToken != "" || calls.Load() != 1 {
		t.Fatalf("work=%+v calls=%d error=%v", work, calls.Load(), err)
	}
	if miningEntry {
		restarted.mining = a.mining
		if _, err := restarted.refreshQuickGenerationMiningLeases(ctx); err != nil {
			t.Fatal(err)
		}
		var remaining int
		var completed bool
		if err := f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM quick_generation_mining_leases WHERE gpu_work_id=$1),completed_at IS NOT NULL FROM gpu_mining_preparations WHERE work_id=$1`, workID).Scan(&remaining, &completed); err != nil || remaining != 0 || !completed || entryMiner.starts.Load() != 2 {
			t.Fatalf("resume starts=%d remaining=%d completed=%v err=%v", entryMiner.starts.Load(), remaining, completed, err)
		}
	}
}
