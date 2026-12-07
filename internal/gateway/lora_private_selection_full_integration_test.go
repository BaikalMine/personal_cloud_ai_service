package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	contentcrypto "ai-access-gateway/internal/content"
	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
	"ai-access-gateway/internal/modelmanager"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/security"
	"ai-access-gateway/internal/store"
	"github.com/lib/pq"
)

// The reserved migrations are parsed from their actual source and applied only
// to this test's isolated schema; the production migration catalog is untouched.
func applyPrivatePreviewTestMigration(t *testing.T, ctx context.Context, db *sql.DB, filename string, version int) {
	t.Helper()
	_, current, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate migration source")
	}
	path := filepath.Join(filepath.Dir(current), "..", "database", filename)
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var statements []string
	foundVersion := 0
	ast.Inspect(file, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			return true
		}
		if key.Name == "version" {
			if lit, ok := kv.Value.(*ast.BasicLit); ok {
				foundVersion, _ = strconv.Atoi(lit.Value)
			}
		}
		if key.Name != "statements" {
			return true
		}
		list, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			t.Fatal("invalid migration statements")
		}
		for _, value := range list.Elts {
			lit, ok := value.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Fatal("nonliteral migration statement")
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			statements = append(statements, s)
		}
		return true
	})
	if foundVersion != version || len(statements) == 0 {
		t.Fatalf("migration %s: version %d, statements %d", filename, foundVersion, len(statements))
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("test migration %s: %v", filename, err)
		}
	}
}

func TestPrivateSelectionPersistenceRetentionAndRetryIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_LORA_PREVIEW_FULL_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated local TEST_LORA_PREVIEW_FULL_DATABASE_URL not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "test_") {
		t.Fatal("test requires local PostgreSQL and a test_ database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := fmt.Sprintf("lora_preview_full_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = root.ExecContext(context.Background(), `DROP SCHEMA `+quoted+` CASCADE`) }()
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	applyPrivatePreviewTestMigration(t, ctx, db, "lora_auto_verification_inference_migration.go", 106)
	applyPrivatePreviewTestMigration(t, ctx, db, "lora_private_preview_migration.go", 107)
	applyPrivatePreviewTestMigration(t, ctx, db, "lora_auto_verification_finalization_migration.go", 108)
	applyPrivatePreviewTestMigration(t, ctx, db, "lora_private_approval_migration.go", 109)
	applyPrivatePreviewTestMigration(t, ctx, db, "lora_auto_vision_items_migration.go", 110)
	applyPrivatePreviewTestMigration(t, ctx, db, "lora_deletion_barrier_migration.go", 111)
	applyPrivatePreviewTestMigration(t, ctx, db, "lora_auto_eligible_count_migration.go", 112)
	queryID := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	ownerID := queryID(`INSERT INTO users(username,password_hash,role,can_use_quick_generation,can_train_image_lora,can_use_advanced_generation_settings,can_generate_text_to_image) VALUES('fixture-owner','disabled','admin',true,true,true,true) RETURNING id`)
	otherID := queryID(`INSERT INTO users(username,password_hash,role,can_use_quick_generation,can_train_image_lora,can_use_advanced_generation_settings,can_generate_text_to_image) VALUES('fixture-other','disabled','admin',true,true,true,true) RETURNING id`)
	repo := store.New(db)
	owner, err := repo.UserByID(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := repo.UserByID(ctx, otherID)
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := contentcrypto.NewCipher("synthetic-preview-integration-secret-at-least-32-bytes")
	if err != nil {
		t.Fatal(err)
	}
	app := &App{store: repo, contentCipher: cipher, csrfSigner: security.NewCSRFSigner("synthetic-preview-csrf-secret"), cfg: Config{MediaSpoolDir: t.TempDir()}}
	jobID, snapshotID := "preview-training-0001", "preview-snapshot-0001"
	snapshotHash := strings.Repeat("b", 64)
	exec(`INSERT INTO lora_dataset_snapshots(id,user_id,name,revision,manifest_cipher,manifest_hash,image_count,size_bytes) VALUES($1,$2,'fixture',1,$3,$4,5,100)`, snapshotID, ownerID, []byte("synthetic"), snapshotHash)
	plan := domain.LoraVerificationPlan{Version: 1, Cases: []domain.LoraVerificationCase{{Prompt: "synthetic object", Seed: "42"}}, Weights: []string{"1"}}
	planBytes, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	planCipher, err := cipher.Encrypt(string(planBytes))
	if err != nil {
		t.Fatal(err)
	}
	job, err := repo.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: jobID, RequestID: jobID, UserID: ownerID, UsernameSnapshot: owner.Username, ProfileID: "profile", Family: "krea2", BaseModel: "base.safetensors", Name: "Synthetic LoRA", OutputName: "adapter", TriggerWord: "fixture", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 100, DatasetPath: "fixture", DatasetSnapshotID: snapshotID, DatasetSnapshotHash: snapshotHash, AutoVerification: &domain.LoraAutoVerificationPlan{ImageLimit: 3, PlanCipher: []byte("fixture"), PlanSHA256: strings.Repeat("a", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	fixture := loraUsageFixture(t)
	fixture.Provenance.GatewayJobID = jobID
	if err := repo.UpdateLoraTrainingJob(ctx, job.ID, store.UpdateLoraTrainingJobParams{State: domain.LoraTrainingCompleted, Provenance: fixture.Provenance, ArtifactName: fixture.Provenance.Artifact.Name, ArtifactBytes: fixture.Provenance.Artifact.Bytes}); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE lora_training_jobs SET agent_job_id='synthetic-agent-0001' WHERE id=$1`, job.ID)
	members, err := plan.Members()
	if err != nil {
		t.Fatal(err)
	}
	batchID, requestID, modelID := "preview-batch-000001", "preview-request-0001", "krea2:synthetic"
	requestHash := strings.Repeat("e", 64)
	params := domain.CreateGenerationBatchParams{PublicID: batchID, UserID: ownerID, UsernameSnapshot: owner.Username, RequestID: requestID, TemplateID: "text-to-image", WorkflowID: "photoflow-krea2", ModelName: "fixture.safetensors", Mode: domain.GenerationBatchLoraVerification, MaxParallel: 1, LoraVerification: &domain.CreateLoraVerificationParams{TrainingJobID: job.ID, TrainingPublicID: jobID, Family: "krea2", ProfileSHA256: fixture.Provenance.ProfileSHA256, Artifact: *fixture.Provenance.Artifact, ModelID: modelID, RequestSHA256: requestHash, PlanCipher: planCipher, Members: members}}
	for i, member := range members {
		params.Jobs = append(params.Jobs, domain.CreateGenerationBatchJobParams{PublicID: fmt.Sprintf("preview-child-%04d", i), RequestID: fmt.Sprintf("preview-child-request-%04d", i), CorrelationID: "preview-trace-0001", Position: i + 1, ExperimentValue: member.Weight, Prepared: domain.PreparedGenerationJob{TemplateID: params.TemplateID, WorkflowID: params.WorkflowID, ModelName: params.ModelName, Seed: member.Seed, PayloadCipher: []byte("synthetic"), Dependencies: []string{"comfyui"}}})
	}
	batch, created, err := repo.CreateGenerationBatch(ctx, params)
	if err != nil || !created {
		t.Fatal(batch, created, err)
	}
	exec(`UPDATE generation_jobs SET state='completed',finished_at=now(),prompt_id=CASE WHEN batch_position=2 THEN 'synthetic-prompt-id' ELSE NULL END WHERE batch_id=$1`, batch.ID)
	jobPublicID := params.Jobs[1].PublicID
	var generationID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM generation_jobs WHERE public_id=$1`, jobPublicID).Scan(&generationID); err != nil {
		t.Fatal(err)
	}
	imageBytes, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	imageHash := sha256.Sum256(imageBytes)
	imageSHA := hex.EncodeToString(imageHash[:])
	imageCipher, err := cipher.EncryptBytes(imageBytes)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := cipher.Encrypt("")
	if err != nil {
		t.Fatal(err)
	}
	eventID := queryID(`INSERT INTO content_events(user_id,generation_job_id,service,kind,external_id,prompt_cipher,response_cipher,metadata_cipher,is_sensitive,sensitivity_classified_at,expires_at) VALUES($1,$2,'comfyui','comfyui_prompt','synthetic-prompt-id',$3,$3,$3,false,now(),now()+interval '1 day') RETURNING id`, ownerID, generationID, empty)
	mediaID := queryID(`INSERT INTO content_media(event_id,media_type,mime_type,original_name,payload_cipher,size_bytes,content_hash,expires_at,visual_sensitivity_classified_at) VALUES($1,'image','image/png','fixture.png',$2,$3,$4,now()+interval '1 day',now()) RETURNING id`, eventID, imageCipher, len(imageBytes), imageSHA)
	t.Run("saved verification without agent PNG or selected preview", func(t *testing.T) {
		if _, err := osexec.LookPath("ffmpeg"); err != nil || runtime.GOOS != "linux" {
			t.Skip("thumbnail rendering requires Linux with ffmpeg")
		}
		get := func(user *User) *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", "/api/lora-training/checkpoint-versions/"+jobID+"/preview", nil)
			r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
			w := httptest.NewRecorder()
			app.handleLoraCheckpointVersions(w, r)
			return w
		}
		w := get(&owner)
		if w.Code != http.StatusOK || http.DetectContentType(w.Body.Bytes()) != "image/png" || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("verification fallback: status %d, type %s", w.Code, w.Header().Get("Content-Type"))
		}
		if w := get(&other); w.Code != http.StatusNotFound {
			t.Fatalf("another admin received status %d", w.Code)
		}
		exec(`UPDATE content_media SET profile_hidden_at=now() WHERE id=$1`, mediaID)
		defer exec(`UPDATE content_media SET profile_hidden_at=NULL WHERE id=$1`, mediaID)
		if w := get(&owner); w.Code != http.StatusNotFound {
			t.Fatalf("hidden frame received status %d", w.Code)
		}
	})
	catalog, err := json.Marshal([]autoPlannerModel{{loraAutoTestModel: loraAutoTestModel{ID: modelID, Name: "Synthetic model", State: "eligible"}}, {loraAutoTestModel: loraAutoTestModel{ID: "synthetic-skipped-model", Name: "Skipped synthetic model", State: "skipped", Reason: "incompatible"}}})
	if err != nil {
		t.Fatal(err)
	}
	catalogCipher, err := cipher.EncryptBytesWithAAD(catalog, autoCatalogAAD(ownerID, jobID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FreezeAutoVerificationCatalog(ctx, ownerID, jobID, catalogCipher, autoHash(catalog), 2); err != nil {
		t.Fatal(err)
	}
	legacy, err := store.New(db).AutoVerificationPlanSnapshot(ctx, ownerID, jobID)
	if err != nil || legacy.EligibleCount.Valid {
		t.Fatalf("legacy catalog: %+v %v", legacy, err)
	}
	if err := store.New(db).SetAutoVerificationEligibleCount(ctx, otherID, jobID, autoHash(catalog), 2, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign recovery: %v", err)
	}
	if err := store.New(db).SetAutoVerificationEligibleCount(ctx, ownerID, jobID, autoHash(catalog), 2, 1); err != nil {
		t.Fatalf("legacy recovery: %v", err)
	}
	if err := store.New(db).SetAutoVerificationEligibleCount(ctx, ownerID, jobID, autoHash(catalog), 2, 1); err != nil {
		t.Fatalf("recovery replay: %v", err)
	}
	if err := store.New(db).SetAutoVerificationEligibleCount(ctx, ownerID, jobID, strings.Repeat("f", 64), 2, 1); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("changed catalog: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_auto_verification_plans SET eligible_count=NULL WHERE training_job_id=$1`, job.ID); err == nil {
		t.Fatal("eligible count was mutable")
	}
	modelPlan := store.AutoVerificationModelPlan{ModelID: modelID, PlanSHA256: requestHash, PlanCipher: []byte("synthetic-plan"), RequestID: requestID, BatchID: batchID, State: "prepared", ImageCount: 2}
	if _, _, err := repo.PrepareAutoVerificationModel(ctx, ownerID, jobID, modelPlan); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.BeginAutoVerificationSubmission(ctx, ownerID, jobID, modelID); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := repo.ReconcileAutoVerificationSubmission(ctx, ownerID, jobID, modelID); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := store.New(db).SetAutoVerificationEligibleCount(ctx, ownerID, jobID, autoHash(catalog), 2, 0); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("count below existing plans: %v", err)
	}
	countJobID := "eligible-count-fixture-001"
	countJob, err := repo.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: countJobID, RequestID: countJobID, UserID: ownerID, UsernameSnapshot: owner.Username, ProfileID: "profile", Family: "flux2-klein", BaseModel: "base.safetensors", Name: "Synthetic count", OutputName: "count", TriggerWord: "fixture", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 100, DatasetPath: "fixture", AutoVerification: &domain.LoraAutoVerificationPlan{ImageLimit: 3, PlanCipher: []byte("fixture"), PlanSHA256: strings.Repeat("a", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE lora_training_jobs SET state='completed' WHERE id=$1`, countJob.ID)
	countDigest := strings.Repeat("c", 64)
	if created, err := repo.FreezeAutoVerificationCatalogWithEligible(ctx, ownerID, countJobID, []byte("synthetic-catalog"), countDigest, 3, 1); err != nil || !created {
		t.Fatalf("freeze count: %v %v", created, err)
	}
	if created, err := store.New(db).FreezeAutoVerificationCatalogWithEligible(ctx, ownerID, countJobID, []byte("new-cipher"), countDigest, 3, 1); err != nil || created {
		t.Fatalf("freeze replay: %v %v", created, err)
	}
	if _, err := store.New(db).FreezeAutoVerificationCatalogWithEligible(ctx, ownerID, countJobID, []byte("new-cipher"), countDigest, 3, 2); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("changed eligible count: %v", err)
	}
	if next, err := store.New(db).NextLoraAutoBatchCandidate(ctx, job.ID); err != nil || next.TrainingID != countJob.ID {
		t.Fatalf("missing eligible plan after restart: %+v %v", next, err)
	}
	skippedPlan := store.AutoVerificationModelPlan{ModelID: "synthetic-eligible", PlanSHA256: countDigest, PlanCipher: []byte("synthetic"), RequestID: "eligible-request-001", BatchID: "eligible-batch-00001", State: "skipped", Reason: "reference_unavailable"}
	if _, created, err := repo.PrepareAutoVerificationModel(ctx, ownerID, countJobID, skippedPlan); err != nil || !created {
		t.Fatalf("skipped Flux plan: %v %v", created, err)
	}
	if _, err := store.New(db).NextLoraAutoBatchCandidate(ctx, job.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("completed catalog with skipped entries repeated: %v", err)
	}
	if deleted, err := repo.DeleteTerminalLoraTrainingJob(ctx, countJob.ID); err != nil || !deleted {
		t.Fatalf("cleanup count fixture: %v %v", deleted, err)
	}
	verification, _, err := repo.CreateAutoVerification(ctx, ownerID, jobID, modelID, requestHash)
	if err != nil {
		t.Fatal(err)
	}
	workID := "synthetic-vision-work"
	exec(`INSERT INTO gpu_resources(id) VALUES('synthetic-gpu')`)
	exec(`INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state) VALUES($1,'synthetic-gpu','lora_auto_verification',$2,$3,'released')`, workID, fmt.Sprintf("lora-auto-verification:%d", verification.ID), ownerID)
	exec(`INSERT INTO gpu_inference_requests(id,lease_token,request_hash,timeout_ms,state,run_token,started_at,completion_code,response_status,response_cipher) VALUES($1,'synthetic-lease',repeat('a',64),1000,'completed','synthetic-run',now(),'executor_terminal',200,$2)`, workID, []byte("synthetic"))
	exec(`INSERT INTO lora_auto_verification_inferences(verification_id,user_id,inference_work_id,metadata_cipher,receipt_cipher,snapshot_id,snapshot_sha256,generation_job_id,media_id,media_sha256) VALUES($1,$2,$3,$4,$4,$5,$6,$7,$8,$9)`, verification.ID, ownerID, workID, []byte("synthetic"), snapshotID, snapshotHash, jobPublicID, mediaID, imageSHA)
	final := autoVisionFinalResult{Version: 1, Status: "needs_review", GenerationJobID: jobPublicID, MediaID: mediaID, Assessment: promptassistant.LoraVerificationAssessment{Status: "needs_review", Description: "Synthetic image", LoraDescription: "Synthetic description", Uncertainties: []string{"Synthetic uncertainty"}}}
	finalPlain, err := json.Marshal(final)
	if err != nil {
		t.Fatal(err)
	}
	finalCipher, err := cipher.EncryptBytesWithAAD(finalPlain, autoVisionFinalAAD(ownerID, verification.ID, workID))
	if err != nil {
		t.Fatal(err)
	}
	resultSHA := autoHash(finalPlain)
	exec(`UPDATE lora_auto_verifications SET state='needs_review',progress=100,revision=1,result_cipher=$2 WHERE id=$1`, verification.ID, finalCipher)
	exec(`INSERT INTO lora_auto_verification_finalizations(verification_id,inference_work_id,response_sha256,result_sha256,lease_sha256) VALUES($1,$2,repeat('a',64),$3,repeat('b',64))`, verification.ID, workID, resultSHA)
	selectValues := url.Values{"csrf": {app.csrfSigner.Token("synthetic-session")}, "model": {modelID}, "result_revision": {"1"}, "result_sha256": {resultSHA}}
	request := func(user *User, method, path string, values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "synthetic-session"})
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		w := httptest.NewRecorder()
		mux := http.NewServeMux()
		app.registerLoraTrainingRoutes(mux)
		mux.ServeHTTP(w, r)
		return w
	}
	selectPath := "/api/lora-training/auto-select/" + jobID
	if w := request(&owner, http.MethodPost, selectPath, selectValues); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("flag default: %d %s", w.Code, w.Body.String())
	}
	app.cfg.LoraPrivateSelectionEnabled = true // Local synthetic fixture only.
	badCSRF := url.Values{"csrf": {"invalid"}, "model": {modelID}, "result_revision": {"1"}, "result_sha256": {resultSHA}}
	if w := request(&owner, http.MethodPost, selectPath, badCSRF); w.Code != http.StatusForbidden {
		t.Fatalf("CSRF: %d %s", w.Code, w.Body.String())
	}
	if w := request(&other, http.MethodPost, selectPath, selectValues); w.Code != http.StatusNotFound {
		t.Fatalf("foreign selection: %d %s", w.Code, w.Body.String())
	}
	exec(`DELETE FROM lora_auto_verification_finalizations WHERE verification_id=$1`, verification.ID)
	if w := request(&owner, http.MethodPost, selectPath, selectValues); w.Code != http.StatusNotFound {
		t.Fatalf("missing assessment: %d %s", w.Code, w.Body.String())
	}
	var previewCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM lora_private_previews`).Scan(&previewCount); err != nil || previewCount != 0 {
		t.Fatal("missing assessment created preview", previewCount, err)
	}
	exec(`INSERT INTO lora_auto_verification_finalizations(verification_id,inference_work_id,response_sha256,result_sha256,lease_sha256) VALUES($1,$2,repeat('a',64),$3,repeat('b',64))`, verification.ID, workID, resultSHA)
	bad := url.Values{"csrf": {selectValues.Get("csrf")}, "model": {modelID}, "result_revision": {"2"}, "result_sha256": {resultSHA}}
	if w := request(&owner, http.MethodPost, selectPath, bad); w.Code != http.StatusConflict {
		t.Fatalf("stale selection: %d %s", w.Code, w.Body.String())
	}
	if w := request(&owner, http.MethodGet, "/api/lora-training/auto-results/"+jobID, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"can_select":true`) {
		t.Fatalf("results: %d %s", w.Code, w.Body.String())
	} else if !strings.Contains(w.Body.String(), `"status":"partial"`) || !strings.Contains(w.Body.String(), `"skipped":1`) || !strings.Contains(w.Body.String(), `"coverage":"skipped"`) {
		t.Fatalf("partial coverage: %s", w.Body.String())
	}
	if w := request(&owner, http.MethodPost, selectPath, selectValues); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"created":true`) {
		t.Fatalf("selection: %d %s", w.Code, w.Body.String())
	}
	// The shared catalog must resolve the selected file, not the group or a
	// stale token, before it can expose the owner's existing private review.
	relative, err := loratraining.ArtifactRelativeName(owner.Username, "krea2", fixture.Provenance.Artifact.Name)
	if err != nil {
		t.Fatal(err)
	}
	rootPath := "C:/Comfy/models/loras"
	item := modelmanager.Item{Path: rootPath + "/" + relative, Hash: fixture.Provenance.Artifact.SHA256, Size: fixture.Provenance.Artifact.Bytes}
	catalogServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/lm/settings":
			_ = json.NewEncoder(w).Encode(map[string]any{"settings": modelmanager.Settings{LoraRoot: rootPath}})
		case "/api/lm/loras/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []modelmanager.Item{item}, "page": 1, "total_pages": 1})
		default:
			http.NotFound(w, r)
		}
	}))
	defer catalogServer.Close()
	inspectionRoot := rootPath
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/jobs/synthetic-agent-0001/inspect" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(loratraining.ArtifactInspection{Version: 1, AgentJobID: "synthetic-agent-0001", GatewayJobID: jobID, Owner: owner.Username, Family: "krea2", ProfileSHA256: fixture.Provenance.ProfileSHA256, Artifact: fixture.Provenance.Artifact, RelativeName: relative, LoraRoot: inspectionRoot, State: "verified", CheckedAt: time.Now(), Models: []loratraining.ModelInspection{}})
	}))
	defer agent.Close()
	app.cfg.ComfyUIUpstream, _ = url.Parse(catalogServer.URL)
	agentURL, _ := url.Parse(agent.URL)
	app.loraTraining = loratraining.NewClient(agentURL, strings.Repeat("x", 32))
	modelToken, err := app.modelToken(modelLibraryToken{Scope: "item", Owner: ownerID, Expires: time.Now().Add(time.Hour).Unix(), Kind: "loras", Path: item.Path, SHA256: item.Hash, Size: item.Size})
	if err != nil {
		t.Fatal(err)
	}
	modelRead := func(user *User, action string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/models/api/"+action+"?"+url.Values{"token": {modelToken}}.Encode(), nil)
		r = r.WithContext(context.WithValue(r.Context(), userCtxKey, user))
		w := httptest.NewRecorder()
		app.handleModelLibraryAPI(w, r)
		return w
	}
	if w := modelRead(&owner, "private-review"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Synthetic description") {
		t.Fatalf("owned catalog review: %d %s", w.Code, w.Body.String())
	}
	if w := modelRead(&owner, "private-preview"); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), imageBytes) {
		t.Fatalf("owned catalog preview: %d", w.Code)
	}
	if w := modelRead(&other, "private-review"); w.Code != http.StatusNotFound {
		t.Fatalf("foreign catalog token: %d", w.Code)
	}
	item.Hash = strings.Repeat("f", 64)
	if w := modelRead(&owner, "private-review"); w.Code != http.StatusNotFound {
		t.Fatalf("changed catalog version: %d", w.Code)
	}
	item.Hash = fixture.Provenance.Artifact.SHA256
	inspectionRoot = "C:/different/loras"
	if w := modelRead(&owner, "private-review"); w.Code != http.StatusNotFound {
		t.Fatalf("mismatched artifact root: %d", w.Code)
	}
	inspectionRoot = rootPath
	stored, err := repo.LoraPrivatePreview(ctx, ownerID, jobID)
	if err != nil || stored.Media.ID == mediaID || bytes.Equal(stored.Media.PayloadCipher, imageBytes) {
		t.Fatal("private encrypted copy", stored.Media.ID, err)
	}
	description, err := cipher.DecryptBytesWithAAD(stored.DescriptionCipher, loraPrivateDescriptionAAD(ownerID, jobID))
	if err != nil || string(description) != "Synthetic description" {
		t.Fatal("description", err)
	}
	clear(description)
	if _, err := repo.LoraPrivatePreview(ctx, otherID, jobID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("foreign preview", err)
	}
	if _, err := repo.ContentMediaByID(ctx, stored.Media.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("private preview exposed in generic content", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE content_media SET expires_at=now()-interval '1 minute' WHERE id=$1`, stored.Media.ID); err == nil {
		t.Fatal("private expiry changed")
	}
	draftValues := url.Values{"csrf": {app.csrfSigner.Token("synthetic-session")}, "preview_revision": {strconv.FormatInt(stored.Revision, 10)}, "result_revision": {"1"}, "result_sha256": {resultSHA}, "description": {"Edited synthetic description"}}
	draftPath := "/api/lora-training/private-review/" + jobID + "/description"
	if w := request(&other, http.MethodPost, draftPath, draftValues); w.Code != http.StatusNotFound {
		t.Fatalf("foreign draft: %d", w.Code)
	}
	if w := request(&owner, http.MethodPost, draftPath, draftValues); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"visibility":"private"`) {
		t.Fatalf("save draft: %d %s", w.Code, w.Body.String())
	}
	if w := request(&owner, http.MethodPost, draftPath, draftValues); w.Code != http.StatusConflict {
		t.Fatalf("stale draft: %d", w.Code)
	}
	// A new App/Store instance simulates a process restart without changing DB state.
	app = &App{store: store.New(db), contentCipher: cipher, csrfSigner: security.NewCSRFSigner("synthetic-preview-csrf-secret"), cfg: Config{MediaSpoolDir: t.TempDir(), LoraPrivateSelectionEnabled: true}}
	if w := request(&owner, http.MethodPost, selectPath, selectValues); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"created":false`) {
		t.Fatalf("retry: %d %s", w.Code, w.Body.String())
	}
	storedAgain, err := repo.LoraPrivatePreview(ctx, ownerID, jobID)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := cipher.DecryptBytesWithAAD(storedAgain.DescriptionCipher, loraPrivateDescriptionAAD(ownerID, jobID))
	if err != nil || string(edited) != "Edited synthetic description" {
		t.Fatal("retry overwrote draft", err)
	}
	clear(edited)
	exec(`UPDATE content_media SET expires_at=now()-interval '1 minute' WHERE id=$1`, mediaID)
	exec(`UPDATE content_events SET expires_at=now()-interval '1 minute' WHERE id=$1`, eventID)
	if _, err := repo.DeleteExpiredMedia(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DeleteExpiredContent(ctx); err != nil {
		t.Fatal(err)
	}
	if w := request(&owner, http.MethodPost, selectPath, selectValues); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"created":false`) {
		t.Fatalf("retry after expiration: %d %s", w.Code, w.Body.String())
	}
	if w := request(&owner, http.MethodGet, "/api/lora-training/private-review/"+jobID+"/preview", nil); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), imageBytes) {
		t.Fatalf("retained preview: %d", w.Code)
	}
	if w := request(&other, http.MethodGet, "/api/lora-training/private-review/"+jobID+"/preview", nil); w.Code != http.StatusNotFound {
		t.Fatalf("foreign retained preview: %d %s", w.Code, w.Body.String())
	}
	if w := request(&owner, http.MethodGet, "/api/lora-training/auto-results/"+jobID, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"private_preview":true`) {
		t.Fatalf("retained result: %d %s", w.Code, w.Body.String())
	}
	approval := url.Values{"csrf": {app.csrfSigner.Token("synthetic-session")}, "preview_revision": {strconv.FormatInt(storedAgain.Revision, 10)}, "result_revision": {"1"}, "result_sha256": {resultSHA}}
	if w := request(&owner, http.MethodPost, "/api/lora-training/private-review/"+jobID+"/approve", approval); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"visibility":"private"`) {
		t.Fatalf("private approval: %d %s", w.Code, w.Body.String())
	}
	if w := request(&owner, http.MethodGet, "/api/lora-training/private-review/"+jobID, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"approved":true`) {
		t.Fatalf("approval read: %d %s", w.Code, w.Body.String())
	}
	draftValues.Set("preview_revision", strconv.FormatInt(storedAgain.Revision, 10))
	draftValues.Set("description", "Revised synthetic description")
	if w := request(&owner, http.MethodPost, draftPath, draftValues); w.Code != http.StatusOK {
		t.Fatalf("edit approved draft: %d %s", w.Code, w.Body.String())
	}
	if w := request(&owner, http.MethodGet, "/api/lora-training/private-review/"+jobID, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"approved":false`) {
		t.Fatalf("changed draft retained approval: %d %s", w.Code, w.Body.String())
	}
	// A completed response is insufficient while the GPU lease is still held.
	exec(`UPDATE gpu_work SET state='held',lease_token='synthetic-lease',lease_until=now()+interval '1 minute' WHERE id=$1`, workID)
	admission, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admission.ExecContext(ctx, `SELECT id FROM lora_training_jobs WHERE id=$1 FOR SHARE`, job.ID); err != nil {
		t.Fatal(err)
	}
	beginResult := make(chan error, 1)
	go func() { beginResult <- repo.BeginLoraDeletion(ctx, job.ID) }()
	select {
	case err := <-beginResult:
		t.Fatalf("barrier did not wait for admission lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	if err := admission.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-beginResult; !errors.Is(err, store.ErrLoraDeletionActive) {
		t.Fatalf("active deletion: %v", err)
	}
	var pending bool
	if err := db.QueryRowContext(ctx, `SELECT deletion_pending FROM lora_training_jobs WHERE id=$1`, job.ID).Scan(&pending); err != nil || !pending {
		t.Fatalf("barrier not durable: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM users WHERE id=$1`, ownerID); err == nil {
		t.Fatal("owner deleted with active GPU")
	} else {
		var pgErr *pq.Error
		if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			t.Fatalf("owner deletion did not report GPU conflict: %v", err)
		}
	}
	var preserved int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM lora_training_jobs WHERE id=$1)+(SELECT count(*) FROM lora_dataset_snapshots WHERE id=$2)+(SELECT count(*) FROM lora_private_previews WHERE training_job_id=$1)+(SELECT count(*) FROM lora_auto_verification_finalizations WHERE verification_id=$3)+(SELECT count(*) FROM lora_auto_verification_inferences WHERE verification_id=$3)`, job.ID, snapshotID, verification.ID).Scan(&preserved); err != nil || preserved != 5 {
		t.Fatalf("owner conflict did not roll back all records: count=%d err=%v", preserved, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM lora_training_jobs WHERE id=$1`, job.ID); err == nil {
		t.Fatal("training deleted with active GPU")
	}
	if w := request(&owner, http.MethodGet, "/api/lora-training/private-review/"+jobID+"/preview", nil); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), imageBytes) {
		t.Fatalf("preview lost during conflict: %d", w.Code)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id) VALUES('blocked-synthetic','synthetic-gpu','lora_auto_verification',$1,$2)`, fmt.Sprintf("lora-auto-verification:%d", verification.ID), ownerID); err == nil {
		t.Fatal("enqueue crossed deletion barrier")
	}
	exec(`UPDATE gpu_work SET state='released',lease_token='',lease_until=NULL WHERE id=$1`, workID)
	if err := repo.BeginLoraDeletion(ctx, job.ID); !errors.Is(err, store.ErrLoraDeletionActive) {
		t.Fatalf("missing release evidence: %v", err)
	}
	exec(`INSERT INTO gpu_work_events(work_id,state,code) VALUES($1,'released','executor_terminal')`, workID)
	exec(`UPDATE gpu_inference_requests SET state='uncertain',completion_code='' WHERE id=$1`, workID)
	if err := repo.BeginLoraDeletion(ctx, job.ID); !errors.Is(err, store.ErrLoraDeletionActive) {
		t.Fatalf("uncertain inference: %v", err)
	}
	exec(`UPDATE gpu_inference_requests SET state='completed',completion_code='executor_terminal' WHERE id=$1`, workID)
	if _, err := db.ExecContext(ctx, `UPDATE gpu_work SET state='waiting' WHERE id=$1`, workID); err == nil {
		t.Fatal("retry crossed deletion barrier")
	}
	if err := repo.BeginLoraDeletion(ctx, job.ID); err != nil {
		t.Fatalf("terminal deletion retry: %v", err)
	}
	ownerDelete, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Account deletion also works without a prior explicit training deletion.
	if _, err := ownerDelete.ExecContext(ctx, `UPDATE lora_training_jobs SET deletion_pending=false WHERE id=$1`, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ownerDelete.ExecContext(ctx, `DELETE FROM users WHERE id=$1`, ownerID); err != nil {
		t.Fatalf("terminal owner deletion: %v", err)
	}
	var ownerLeft int
	if err := ownerDelete.QueryRowContext(ctx, `SELECT count(*) FROM content_media WHERE id=$1`, stored.Media.ID).Scan(&ownerLeft); err != nil || ownerLeft != 0 {
		t.Fatalf("owner preview cascade: %d %v", ownerLeft, err)
	}
	if err := ownerDelete.Rollback(); err != nil {
		t.Fatal(err)
	}
	trainingDelete, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trainingDelete.ExecContext(ctx, `DELETE FROM lora_training_jobs WHERE id=$1`, job.ID); err != nil {
		t.Fatalf("delete training: %v", err)
	}
	var left int
	if err := trainingDelete.QueryRowContext(ctx, `SELECT count(*) FROM content_media WHERE id=$1`, stored.Media.ID).Scan(&left); err != nil || left != 0 {
		t.Fatal("private media not removed", left, err)
	}
	if err := trainingDelete.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM lora_auto_verification_inferences WHERE verification_id=$1)+(SELECT count(*) FROM lora_auto_verification_finalizations WHERE verification_id=$1)`, verification.ID).Scan(&left); err != nil || left != 0 {
		t.Fatal("verification bindings not removed", left, err)
	}
	if err := trainingDelete.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM users WHERE id=$1`, ownerID); err != nil {
		t.Fatalf("committed owner deletion after completion: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM lora_dataset_snapshots WHERE id=$1)+(SELECT count(*) FROM content_media WHERE id=$2)+(SELECT count(*) FROM lora_auto_verification_inferences WHERE verification_id=$3)+(SELECT count(*) FROM lora_auto_verification_finalizations WHERE verification_id=$3)`, snapshotID, stored.Media.ID, verification.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("owner deletion left records: count=%d err=%v", left, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM lora_training_jobs WHERE id=$1 AND user_id IS NULL AND dataset_snapshot_id IS NULL`, job.ID).Scan(&left); err != nil || left != 1 {
		t.Fatalf("training was not retained and anonymized: count=%d err=%v", left, err)
	}
}
