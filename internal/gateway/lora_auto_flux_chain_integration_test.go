package gateway

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/store"
	"github.com/lib/pq"
)

// Only synthetic images and local mock HTTP servers are used. The database is
// an isolated schema in a disposable local test_ database; no GPU is started.
func TestAutoFluxPlannerBatchRecoveryIntegration(t *testing.T) {
	runAutoFluxChainIntegration(t, false, 0, false, false)
}

func TestAutoFluxVisionPreviewFullChainIntegration(t *testing.T) {
	runAutoFluxChainIntegration(t, true, 0, false, false)
}

func TestAutoFluxMultipleModelsBudgetAndRecoveryIntegration(t *testing.T) {
	for _, budget := range []int{6, 16} {
		t.Run(fmt.Sprintf("budget_%d", budget), func(t *testing.T) { runAutoFluxChainIntegration(t, false, budget, false, false) })
	}
}

func TestAutoFluxPolicyRevokedBeforeBatchCommitIntegration(t *testing.T) {
	runAutoFluxChainIntegration(t, false, 6, true, false)
}

func TestAutoFluxScheduledFailureAndOwnerRetryIntegration(t *testing.T) {
	runAutoFluxChainIntegration(t, false, 6, false, true)
}

func runAutoFluxChainIntegration(t *testing.T, full bool, coverageBudget int, policyRace bool, scheduleFailure bool) {
	t.Helper()
	dsn := os.Getenv("TEST_LORA_AUTO_FLUX_DATABASE_URL")
	if dsn == "" { t.Skip("local synthetic TEST_LORA_AUTO_FLUX_DATABASE_URL not set") }
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "test_") { t.Fatal("requires a local disposable test_ database") }
	root, err := sql.Open("postgres", dsn)
	if err != nil { t.Fatal(err) }
	defer root.Close()
	schema := fmt.Sprintf("auto_flux_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err = root.Exec(`CREATE SCHEMA `+quoted); err != nil { t.Fatal(err) }
	defer func() { _, _ = root.Exec(`DROP SCHEMA `+quoted+` CASCADE`) }()
	q := u.Query(); q.Set("search_path", schema); u.RawQuery = q.Encode()
	t.Setenv("TEST_DATABASE_URL", u.String())
	f := newDispatchFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	exec := func(query string, args ...any) { t.Helper(); if _, err := f.db.ExecContext(ctx, query, args...); err != nil { t.Fatal(err) } }
	if coverageBudget != 0 {
		exec(`UPDATE users SET role='user',can_train_image_lora=true,can_use_quick_generation=true,can_use_advanced_generation_settings=true,can_generate_image_to_image=true WHERE id=$1`, f.user.ID)
		f.user, err = f.app.store.UserByID(ctx, f.user.ID)
		if err != nil { t.Fatal(err) }
	}
	// Test-only migrations in the isolated schema, never the production catalog.
	if full {
		for _, m := range []struct{ file string; version int }{
			{"lora_auto_verification_inference_migration.go", 106},
			{"lora_private_preview_migration.go", 107},
			{"lora_auto_verification_finalization_migration.go", 108},
			{"lora_private_approval_migration.go", 109},
			{"lora_auto_vision_items_migration.go", 110},
			{"lora_deletion_barrier_migration.go", 111},
		} { applyPrivatePreviewTestMigration(t, ctx, f.db, m.file, m.version) }
		for _, m := range []struct{ version int; name string }{{106, "lora_auto_verification_inference"}, {108, "lora_auto_verification_finalization"}} {
			exec(`INSERT INTO schema_migrations(version,name,checksum) VALUES($1,$2,$3)`, m.version, m.name, strings.Repeat("0", 64))
		}
	} else {
		exec(`ALTER TABLE lora_training_jobs ADD COLUMN deletion_pending boolean NOT NULL DEFAULT false`)
		exec(`CREATE FUNCTION lora_deletion_gpu_active(bigint) RETURNS boolean LANGUAGE sql AS $$ SELECT false $$`)
	}
	applyPrivatePreviewTestMigration(t, ctx, f.db, "lora_auto_eligible_count_migration.go", 112)
	applyPrivatePreviewTestMigration(t, ctx, f.db, "lora_auto_input_plan_migration.go", 113)
	applyPrivatePreviewTestMigration(t, ctx, f.db, "lora_auto_budget_migration.go", 116)
	if scheduleFailure { applyPrivatePreviewTestMigration(t, ctx, f.db, "lora_auto_budget_schedule_migration.go", 119) }
	a := f.app
	image := datasetTestPNG(t, 256, 256)
	asset, err := a.persistLoraDatasetImage(ctx, f.user.ID, "synthetic.png", bytes.NewReader(image))
	if err != nil { t.Fatal(err) }
	manifest := domain.LoraDatasetManifest{Version: 1, Settings: domain.LoraDatasetSettings{TriggerWord: "synthetic", ConceptType: "object"}, Images: []domain.LoraDatasetImage{{ID: "synthetic-image-0001", AssetID: asset.ID}}}
	manifestCipher, snapshotHash, err := a.encryptLoraDatasetManifest(manifest)
	if err != nil { t.Fatal(err) }
	snapshotID, jobID := "synthetic-flux-snapshot", "synthetic-flux-training"
	exec(`INSERT INTO lora_dataset_snapshots(id,user_id,name,revision,manifest_cipher,manifest_hash,image_count,size_bytes) VALUES($1,$2,'synthetic',1,$3,$4,1,$5)`, snapshotID, f.user.ID, manifestCipher, snapshotHash, len(image))
	exec(`INSERT INTO lora_dataset_asset_refs(asset_id,snapshot_id) VALUES($1,$2)`, asset.ID, snapshotID)
	budget := 3
	if coverageBudget != 0 { budget = coverageBudget }
	plan, err := a.makeLoraAutoVerificationPlan(f.user.ID, jobID, "synthetic", &loraAutoVerificationRequest{ImageLimit: budget})
	if err != nil { t.Fatal(err) }
	fixture := loraUsageFixture(t)
	fixture.Family = "flux2-klein"
	fixture.Provenance.GatewayJobID = jobID
	fixture.Provenance.Profile.Family = fixture.Family
	fixture.Provenance.Profile.ModelVersion = "klein-base-9b"
	fixture.Provenance.ProfileSHA256 = fixture.Provenance.Profile.Hash()
	p := fixture.Provenance
	training, err := a.store.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: jobID, RequestID: jobID, UserID: f.user.ID, UsernameSnapshot: f.user.Username, ProfileID: fixture.ProfileID, Family: fixture.Family, BaseModel: fixture.BaseModel, Name: "synthetic", OutputName: "synthetic", TriggerWord: "synthetic", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 100, DatasetPath: "synthetic", DatasetSnapshotID: snapshotID, DatasetSnapshotHash: snapshotHash, AutoVerification: plan})
	if err != nil { t.Fatal(err) }
	if err = a.store.UpdateLoraTrainingJob(ctx, training.ID, store.UpdateLoraTrainingJobParams{State: domain.LoraTrainingCompleted, Provenance: p, ArtifactName: p.Artifact.Name, ArtifactBytes: p.Artifact.Bytes}); err != nil { t.Fatal(err) }
	exec(`UPDATE lora_training_jobs SET agent_job_id=$2 WHERE id=$1`, training.ID, fixture.AgentJobID)
	info := compatibilityFixtureObjectInfo(t)
	loader := info["UNETLoader"]
	var options []json.RawMessage
	if err = json.Unmarshal(loader.Input.Required["unet_name"], &options); err != nil || len(options) == 0 { t.Fatal("model options", err) }
	modelNames := []string{`Flux2\synthetic-a.safetensors`, `Flux2\synthetic-b.safetensors`}
	if coverageBudget != 0 {
		modelNames = nil
		for i := 0; i < 8; i++ { modelNames = append(modelNames, fmt.Sprintf(`Flux2\synthetic-compatible-%02d.safetensors`, i)) }
		modelNames = append(modelNames, `Flux2\synthetic-incompatible-01.safetensors`, `Flux2\synthetic-incompatible-02.safetensors`)
	}
	options[0], _ = json.Marshal(modelNames)
	loader.Input.Required["unet_name"], _ = json.Marshal(options); info["UNETLoader"] = loader
	reference, err := loratraining.ArtifactRelativeName(f.user.Username, fixture.Family, fixture.ArtifactName)
	if err != nil { t.Fatal(err) }
	loader = info["LoraLoader"]
	if err = json.Unmarshal(loader.Input.Required["lora_name"], &options); err != nil || len(options) == 0 { t.Fatal("lora options", err) }
	options[0], _ = json.Marshal([]string{reference}); loader.Input.Required["lora_name"], _ = json.Marshal(options); info["LoraLoader"] = loader
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req loratraining.ArtifactInspectionRequest
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil { http.Error(w, "bad inspection", 400); return }
		out := loratraining.ArtifactInspection{Version: 1, AgentJobID: fixture.AgentJobID, GatewayJobID: jobID, Owner: f.user.Username, Family: fixture.Family, ProfileSHA256: p.ProfileSHA256, Artifact: p.Artifact, RelativeName: reference, State: "verified", CheckedAt: time.Now()}
		for _, name := range req.Models {
			name, _ = loratraining.ModelRelativeName(name)
			item := loratraining.ModelInspection{Name: name, State: "compatible", Architecture: "flux2-klein-9b"}
			if strings.Contains(name, "synthetic-incompatible") { item.State, item.Architecture = "incompatible", "flux2-klein-4b" }
			out.Models = append(out.Models, item)
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer agent.Close()
	agentURL, _ := url.Parse(agent.URL); a.loraTraining = loratraining.NewClient(agentURL, strings.Repeat("test", 8))
	var mu sync.Mutex
	var uploads int
	var uploaded []byte
	uploadedByName := map[string][]byte{}
	uploadCountByName := map[string]int{}
	output := datasetTestPNG(t, 257, 256)
	prompts := 0
	failLookup := true
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock(); defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/object_info": _ = json.NewEncoder(w).Encode(info)
		case r.Method == http.MethodPost && r.URL.Path == "/upload/image":
			file, header, err := r.FormFile("image"); if err != nil { http.Error(w, "image", 400); return }; defer file.Close(); uploaded, _ = io.ReadAll(file); uploads++
			name := r.FormValue("subfolder") + "/" + header.Filename
			uploadedByName[name] = bytes.Clone(uploaded); uploadCountByName[name]++
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodGet && r.URL.Path == "/view" && r.URL.Query().Get("type") == "input":
			if failLookup { failLookup = false; http.Error(w, "synthetic lost lookup", 503); return }
			name := r.URL.Query().Get("subfolder") + "/" + r.URL.Query().Get("filename")
			body, exists := uploadedByName[name]; if !exists { http.NotFound(w, r); return }; _, _ = w.Write(body)
		case full && r.Method == http.MethodGet && r.URL.Path == "/view":
			w.Header().Set("Content-Type", "image/png"); _, _ = w.Write(output)
		case full && r.Method == http.MethodPost && r.URL.Path == "/prompt":
			prompts++; _ = json.NewEncoder(w).Encode(map[string]any{"prompt_id": fmt.Sprintf("%016x", prompts)})
		case full && r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/history/"):
			id := strings.TrimPrefix(r.URL.Path, "/history/")
			_ = json.NewEncoder(w).Encode(map[string]any{id: map[string]any{"status": map[string]any{"completed": true, "status_str": "success"}, "outputs": map[string]any{"1": map[string]any{"images": []any{map[string]any{"filename": id + ".png", "subfolder": "", "type": "output"}}}}}})
		case full && r.Method == http.MethodGet && r.URL.Path == "/queue": _, _ = w.Write([]byte(`{"queue_running":[],"queue_pending":[]}`))
		default: http.NotFound(w, r)
		}
	}))
	defer comfy.Close()
	a.cfg.ComfyUIUpstream, _ = url.Parse(comfy.URL)
	failedModel := ""
	if scheduleFailure {
		ids := make([]string, 0, 8)
		for _, name := range modelNames { if !strings.Contains(name, "synthetic-incompatible") { ids = append(ids, generationModelID(modelFamilyFlux2, name)) } }
		sort.Strings(ids); failedModel = ids[0]
		input, _, err := a.resolveLoraAutoReference(ctx, f.user.ID, jobID, failedModel)
		if err != nil { t.Fatal("synthetic failure identity", err) }
		exec(fmt.Sprintf(`CREATE FUNCTION synthetic_auto_input_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.id='%s' THEN RAISE EXCEPTION 'synthetic input reservation failure'; END IF; RETURN NEW; END $$`, input.InputID))
		exec(`CREATE TRIGGER synthetic_auto_input_failure BEFORE INSERT ON comfy_input_assets FOR EACH ROW EXECUTE FUNCTION synthetic_auto_input_failure()`)
	}
	if err = a.planAutoVerification(ctx, f.user.ID, jobID); err == nil { t.Fatal("lost upload lookup not detected") }
	frozenBefore, err := a.store.AutoVerificationPlanSnapshot(ctx, f.user.ID, jobID)
	if err != nil || !frozenBefore.CatalogSHA256.Valid { t.Fatal("catalog was not frozen before upload", err) }
	if coverageBudget != 0 {
		var unknownInputs, reservedBudgets, modelsBeforeRetry int
		if err = f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM lora_auto_input_plans WHERE training_job_id=$1 AND state='unknown'),(SELECT count(*) FROM lora_auto_budget_reservations WHERE training_job_id=$1 AND state='reserved'),(SELECT count(*) FROM lora_auto_verification_model_plans WHERE training_job_id=$1)`, training.ID).Scan(&unknownInputs, &reservedBudgets, &modelsBeforeRetry); err != nil || unknownInputs != 1 || reservedBudgets != 1 || modelsBeforeRetry != 0 { t.Fatal("upload crash state", unknownInputs, reservedBudgets, modelsBeforeRetry, err) }
	}
	if err = a.planAutoVerification(ctx, f.user.ID, jobID); err != nil { t.Fatal("restart planning", err) }
	frozenAfter, err := a.store.AutoVerificationPlanSnapshot(ctx, f.user.ID, jobID)
	if err != nil || frozenAfter.CatalogSHA256 != frozenBefore.CatalogSHA256 || !bytes.Equal(frozenAfter.CatalogCipher, frozenBefore.CatalogCipher) { t.Fatal("frozen catalog changed after upload crash", err) }
	if scheduleFailure {
		runAutoFluxScheduledFailureTest(t,ctx,f,jobID,training.ID,failedModel,func() { mu.Lock(); defer mu.Unlock(); if uploads != 2 { t.Fatal("unexpected initial uploads",uploads) } })
		mu.Lock(); got := uploads; mu.Unlock(); if got != 3 { t.Fatal("unexpected retry uploads",got) }
		return
	}
	mu.Lock(); count := uploads; mu.Unlock()
	expectedPrepared, expectedModels := 1, 2
	if coverageBudget != 0 { expectedModels = 8; expectedPrepared = budget / 2; if expectedPrepared > expectedModels { expectedPrepared = expectedModels } }
	if count != expectedPrepared { t.Fatal("upload repeated or budget bypassed", count, expectedPrepared) }
	mu.Lock()
	for name, attempts := range uploadCountByName { if attempts != 1 { mu.Unlock(); t.Fatal("repeated input upload", name, attempts) } }
	mu.Unlock()
	plans, err := a.store.ListAutoVerificationModelPlans(ctx, f.user.ID, jobID)
	if err != nil || len(plans) != expectedModels { t.Fatal("model plans", plans, err) }
	var prepared string
	preparedIDs := map[string]bool{}
	for _, m := range plans { if m.State == "prepared" { prepared = m.ModelID; preparedIDs[m.ModelID] = true } else if m.State != "budget_exhausted" { t.Fatal("unexpected model state", m.State) } }
	if prepared == "" { t.Fatal("missing prepared model") }
	if len(preparedIDs) != expectedPrepared { t.Fatal("missing eligible models", len(preparedIDs), expectedPrepared) }
	if coverageBudget != 0 { assertAutoFluxCoverage(t, ctx, f, jobID, modelNames, plans, expectedPrepared) }
	if coverageBudget != 0 {
		exec(`UPDATE users SET can_generate_image_to_image=false WHERE id=$1`, f.user.ID)
		if err := a.orchestrateAutoVerificationSnapshot(ctx, f.user.ID, jobID); err == nil { t.Fatal("revoked image-to-image permission accepted") }
		exec(`UPDATE users SET can_generate_image_to_image=true WHERE id=$1`, f.user.ID)
		if err := a.store.SaveGenerationAccessPolicy(ctx, domain.GenerationAccessPolicy{UserID: f.user.ID, ModelIDs: []string{"synthetic-denied-model"}}); err != nil { t.Fatal(err) }
		if err := a.orchestrateAutoVerificationSnapshot(ctx, f.user.ID, jobID); err == nil { t.Fatal("revoked model policy accepted") }
		if err := a.store.SaveGenerationAccessPolicy(ctx, domain.GenerationAccessPolicy{UserID: f.user.ID}); err != nil { t.Fatal(err) }
		var premature int
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM generation_batches WHERE user_id=$1`, f.user.ID).Scan(&premature); err != nil || premature != 0 { t.Fatal("batch created without rights", premature, err) }
	}
	if policyRace {
		exec(`CREATE FUNCTION synthetic_flux_policy_revoke() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN UPDATE quick_generation_access_policies SET model_ids='["synthetic-denied-model"]'::jsonb WHERE user_id=(SELECT user_id FROM lora_training_jobs WHERE id=NEW.training_job_id); RETURN NEW; END $$`)
		exec(`CREATE TRIGGER synthetic_flux_policy_revoke AFTER UPDATE ON lora_auto_verification_model_plans FOR EACH ROW WHEN (OLD.state='prepared' AND NEW.state='unknown') EXECUTE FUNCTION synthetic_flux_policy_revoke()`)
		if err := a.orchestrateAutoVerificationSnapshot(ctx, f.user.ID, jobID); err == nil { t.Fatal("policy revocation did not block batch") }
		var unknownModel string
		if err := f.db.QueryRowContext(ctx, `SELECT model_id FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND state='unknown'`, training.ID).Scan(&unknownModel); err != nil { t.Fatal("missing uncertain submission", err) }
		var batchCount, used int
		if err := f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM generation_batches WHERE user_id=$1),(SELECT generation_total_used FROM users WHERE id=$1)`, f.user.ID).Scan(&batchCount, &used); err != nil || batchCount != 0 || used != 0 { t.Fatal("revoked batch or quota", batchCount, used, err) }
		exec(`DROP TRIGGER synthetic_flux_policy_revoke ON lora_auto_verification_model_plans`)
		if err := a.store.SaveGenerationAccessPolicy(ctx, domain.GenerationAccessPolicy{UserID: f.user.ID}); err != nil { t.Fatal(err) }
		if err := a.orchestrateAutoVerificationModel(ctx, f.user.ID, jobID, unknownModel); !errors.Is(err, errAutoBatchUnconfirmed) { t.Fatal("unknown submission retried", err) }
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM generation_batches WHERE user_id=$1`, f.user.ID).Scan(&batchCount); err != nil || batchCount != 0 { t.Fatal("unexpected retry batch", batchCount, err) }
		return
	}
	exec(`CREATE FUNCTION synthetic_flux_bind_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.state='submitted' THEN RAISE EXCEPTION 'synthetic bind crash'; END IF; RETURN NEW; END $$`)
	exec(`CREATE TRIGGER synthetic_flux_bind_failure BEFORE UPDATE ON lora_auto_verification_model_plans FOR EACH ROW EXECUTE FUNCTION synthetic_flux_bind_failure()`)
	if err = a.orchestrateAutoVerificationSnapshot(ctx, f.user.ID, jobID); err == nil { t.Fatal("bind failure ignored") }
	if coverageBudget != 0 {
		var uncertainCount, committedCount int
		if err = f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND state='unknown'),(SELECT count(*) FROM generation_batches WHERE user_id=$2)`, training.ID, f.user.ID).Scan(&uncertainCount, &committedCount); err != nil || uncertainCount != expectedPrepared || committedCount != expectedPrepared { t.Fatal("batch crash state", uncertainCount, committedCount, expectedPrepared, err) }
	}
	var uncertain string
	if err = f.db.QueryRowContext(ctx, `SELECT state FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND model_id=$2`, training.ID, prepared).Scan(&uncertain); err != nil || uncertain != "unknown" { t.Fatal("uncertain batch state", uncertain, err) }
	exec(`DROP TRIGGER synthetic_flux_bind_failure ON lora_auto_verification_model_plans`)
	if coverageBudget != 0 {
		candidate := store.LoraAutoBatchCandidate{TrainingID: training.ID, UserID: f.user.ID, TrainingPublicID: jobID}
		cursor, dispatches := int64(0), 0
		ops := autoBatchWorkerOps{
			next: func(context.Context, int64) (store.LoraAutoBatchCandidate, error) { return candidate, nil },
			validate: func(context.Context, store.LoraAutoBatchCandidate) error { return nil },
			plan: func(context.Context, store.LoraAutoBatchCandidate) error { return errors.New("synthetic planning outage") },
			recoverUnknown: a.recoverUnsupportedAutoBatchUnknown,
			orchestrate: func(context.Context, store.LoraAutoBatchCandidate) error { dispatches++; return nil },
		}
		if _, err := runAutoBatchWorkerCycle(ctx, &cursor, ops); !errors.Is(err, errAutoBatchWorkerPlan) || dispatches != 0 { t.Fatal("lookup-only recovery during planning failure", err, dispatches) }
		var recovered int
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND state='submitted'`, training.ID).Scan(&recovered); err != nil || recovered != expectedPrepared { t.Fatal("unknown batches not recovered during planning failure", recovered, err) }
	}
	if err = a.orchestrateAutoVerificationSnapshot(ctx, f.user.ID, jobID); err != nil { t.Fatal("batch recovery", err) }
	if err = a.orchestrateAutoVerificationSnapshot(ctx, f.user.ID, jobID); err != nil { t.Fatal("batch recovery replay", err) }
	plans, err = a.store.ListAutoVerificationModelPlans(ctx, f.user.ID, jobID)
	if err != nil { t.Fatal(err) }
	for _, m := range plans { if m.ModelID == prepared && m.State != "submitted" { t.Fatal("batch not bound", m.State) } }
	var batches int
	if err = f.db.QueryRowContext(ctx, `SELECT count(*) FROM generation_batches WHERE user_id=$1`, f.user.ID).Scan(&batches); err != nil || batches != expectedPrepared { t.Fatal("duplicate or missing batches", batches, expectedPrepared, err) }
	for _, m := range plans { if preparedIDs[m.ModelID] && m.State != "submitted" { t.Fatal("eligible model not recovered", m.ModelID, m.State) } }
	if coverageBudget != 0 {
		var boundCount, children int
		if err = f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM lora_auto_input_plans i JOIN lora_auto_budget_reservations b ON b.input_id=i.input_id JOIN lora_auto_verification_model_plans m ON m.training_job_id=i.training_job_id AND m.model_sha256=i.model_sha256 JOIN comfy_input_assets a ON a.id=i.input_id WHERE i.training_job_id=$1 AND i.state='bound' AND b.state='consumed' AND m.state='submitted' AND NOT a.lora_auto_pin),(SELECT count(*) FROM generation_input_references r JOIN generation_jobs g ON g.id=r.job_id JOIN generation_batches b ON b.id=g.batch_id WHERE b.user_id=$2 AND g.input_references_verified)`, training.ID, f.user.ID).Scan(&boundCount, &children); err != nil || boundCount != expectedPrepared || children != 2*expectedPrepared { t.Fatal("recovered input bindings", boundCount, children, err) }
		mu.Lock(); afterRecovery := uploads; mu.Unlock()
		if afterRecovery != expectedPrepared { t.Fatal("upload repeated after batch crash", afterRecovery, expectedPrepared) }
		finalSnapshot, snapshotErr := a.store.AutoVerificationPlanSnapshot(ctx, f.user.ID, jobID)
		if snapshotErr != nil || finalSnapshot.CatalogSHA256 != frozenBefore.CatalogSHA256 || !bytes.Equal(finalSnapshot.CatalogCipher, frozenBefore.CatalogCipher) { t.Fatal("catalog changed after batch recovery", snapshotErr) }
	}
	if full {
		runAutoFluxVisionPreview(t, ctx, f, jobID, training.ID, prepared, output)
		mu.Lock(); gotPrompts, gotUploads := prompts, uploads; mu.Unlock()
		if gotPrompts != 2 || gotUploads != 1 { t.Fatal("unexpected mock requests", gotPrompts, gotUploads) }
	}
}

func assertAutoFluxCoverage(t *testing.T, ctx context.Context, f *dispatchFixture, jobID string, names []string, plans []store.AutoVerificationModelPlan, expectedPrepared int) {
	t.Helper()
	snapshot, err := f.app.store.AutoVerificationPlanSnapshot(ctx, f.user.ID, jobID)
	if err != nil || !snapshot.CatalogSHA256.Valid || !snapshot.CatalogCount.Valid || !snapshot.EligibleCount.Valid || snapshot.CatalogCount.Int64 != 10 || snapshot.EligibleCount.Int64 != 8 { t.Fatal("frozen coverage counts", snapshot.CatalogCount, snapshot.EligibleCount, err) }
	plain, err := f.app.contentCipher.DecryptBytesWithAAD(snapshot.CatalogCipher, autoCatalogAAD(f.user.ID, jobID))
	if err != nil || autoHash(plain) != snapshot.CatalogSHA256.String { t.Fatal("catalog authentication", err) }
	defer clear(plain)
	var catalog []autoPlannerModel
	if err = json.Unmarshal(plain, &catalog); err != nil || len(catalog) != 10 { t.Fatal("catalog decode", err, len(catalog)) }
	byID := make(map[string]store.AutoVerificationModelPlan, len(plans))
	for _, p := range plans { if _, exists := byID[p.ModelID]; exists { t.Fatal("duplicate model plan", p.ModelID) }; byID[p.ModelID] = p }
	ids := make([]string, 0, 8)
	for _, name := range names { if !strings.Contains(name, "synthetic-incompatible") { ids = append(ids, generationModelID(modelFamilyFlux2, name)) } }
	sort.Strings(ids)
	expected := make(map[string]string, len(ids))
	for i, id := range ids { state := "budget_exhausted"; if i < expectedPrepared { state = "prepared" }; expected[id] = state }
	seen := make(map[string]bool, len(catalog))
	for _, entry := range catalog {
		if seen[entry.ID] { t.Fatal("duplicate catalog model", entry.ID) }; seen[entry.ID] = true
		want, eligible := expected[entry.ID]
		if !eligible {
			if !strings.Contains(entry.Name, "synthetic-incompatible") || entry.State != "skipped" || entry.Reason == "" { t.Fatal("incompatible catalog entry", entry) }
			if _, exists := byID[entry.ID]; exists { t.Fatal("incompatible model was planned", entry.ID) }
			continue
		}
		p, exists := byID[entry.ID]
		if !exists || entry.State != "eligible" || p.State != want || entry.Values.Get("input_image") == "" { t.Fatal("missing or misclassified eligible model", entry.ID, entry.State, p.State, want) }
		requestID, batchID := autoPlannerIDs(jobID, entry.ID)
		_, digest, err := loraVerificationRequest(entry.Values)
		if err != nil || p.PlanSHA256 != digest || p.RequestID != requestID || p.BatchID != batchID || p.ImageCount != 2 { t.Fatal("model plan identity", entry.ID, err) }
		var budgetState, inputState string
		var pinned bool
		err = f.db.QueryRowContext(ctx, `SELECT b.state,i.state,a.lora_auto_pin FROM lora_auto_budget_reservations b JOIN lora_auto_input_plans i ON i.input_id=b.input_id JOIN comfy_input_assets a ON a.id=i.input_id JOIN lora_training_jobs t ON t.id=b.training_job_id WHERE t.public_id=$1 AND b.user_id=$2 AND b.model_id=$3 AND b.request_sha256=$4 AND b.request_id=$5 AND b.batch_id=$6 AND a.subfolder||'/'||a.filename=$7`, jobID, f.user.ID, entry.ID, digest, requestID, batchID, entry.Values.Get("input_image")).Scan(&budgetState, &inputState, &pinned)
		if err != nil || (want == "prepared" && (budgetState != "reserved" || inputState != "stored" || !pinned)) || (want == "budget_exhausted" && (budgetState != "budget_exhausted" || inputState != "cancelled" || pinned)) { t.Fatal("budget/input state", entry.ID, budgetState, inputState, pinned, err) }
	}
	for _, name := range names { if !seen[generationModelID(modelFamilyFlux2, name)] { t.Fatal("model missing from catalog", name) } }
}
