package store_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

// This test applies migration 106 without recording it. Never point the
// explicitly named environment variable at a shared or production database.
func autoClaimDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL")
	if dsn == "" { t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set") }
	db, err := database.Open(context.Background(), dsn)
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(context.Background(), db); err != nil { t.Fatal(err) }
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass('public.lora_auto_verification_inferences') IS NOT NULL`).Scan(&exists); err != nil { t.Fatal(err) }
	if !exists {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "database", "lora_auto_verification_inference_migration.go"), nil, 0)
		if err != nil { t.Fatal(err) }
		var statements []string
		ast.Inspect(file, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr); if !ok { return true }
			key, ok := kv.Key.(*ast.Ident); if !ok || key.Name != "statements" { return true }
			list, ok := kv.Value.(*ast.CompositeLit); if !ok { t.Fatal("migration statements not found") }
			for _, item := range list.Elts {
				literal, ok := item.(*ast.BasicLit); if !ok || literal.Kind != token.STRING { t.Fatal("migration statement is not a literal") }
				value, err := strconv.Unquote(literal.Value); if err != nil { t.Fatal(err) }; statements = append(statements, value)
			}
			return false
		})
		if len(statements) != 3 { t.Fatalf("unexpected migration 106: %d statements", len(statements)) }
		tx, err := db.Begin(); if err != nil { t.Fatal(err) }
		defer tx.Rollback()
		for _, statement := range statements { if _, err := tx.Exec(statement); err != nil { t.Fatal(err) } }
		if err := tx.Commit(); err != nil { t.Fatal(err) }
	}
	return db
}

func applyAutoFinalizationTestMigration(t *testing.T, db *sql.DB) {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass('public.lora_auto_verification_finalizations') IS NOT NULL`).Scan(&exists); err != nil { t.Fatal(err) }
	if exists { return }
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "database", "lora_auto_verification_finalization_migration.go"), nil, 0)
	if err != nil { t.Fatal(err) }
	var statements []string
	ast.Inspect(file, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr); if !ok { return true }
		key, ok := kv.Key.(*ast.Ident); if !ok || key.Name != "statements" { return true }
		list, ok := kv.Value.(*ast.CompositeLit); if !ok { t.Fatal("finalization statements not found") }
		for _, item := range list.Elts {
			literal, ok := item.(*ast.BasicLit); if !ok || literal.Kind != token.STRING { t.Fatal("migration statement is not a literal") }
			value, err := strconv.Unquote(literal.Value); if err != nil { t.Fatal(err) }; statements = append(statements, value)
		}
		return false
	})
	if len(statements) != 2 { t.Fatalf("unexpected finalization migration: %d statements", len(statements)) }
	tx, err := db.Begin(); if err != nil { t.Fatal(err) }
	defer tx.Rollback()
	for _, statement := range statements { if _, err := tx.Exec(statement); err != nil { t.Fatal(err) } }
	if err := tx.Commit(); err != nil { t.Fatal(err) }
}

type autoClaimFixture struct {
	db *sql.DB
	repo *store.Store
	userID, verificationID, mediaID int64
	workID, assetID, snapshotID, generationID string
	source store.AutoVerificationInferenceSource
	executor domain.GPUInferenceExecutor
}

func newAutoClaimFixture(t *testing.T, db *sql.DB) *autoClaimFixture {
	return newAutoClaimFixtureWithSubmit(t, db, true)
}

func newAutoClaimFixtureWithSubmit(t *testing.T, db *sql.DB, submit bool) *autoClaimFixture {
	t.Helper()
	ctx := context.Background()
	suffix := fmt.Sprintf("%x", time.Now().UnixNano())
	key := func(s string) string { return s + "-fixture-" + suffix }
	hash := strings.Repeat("a", 64)
	f := &autoClaimFixture{db: db, repo: store.New(db), workID: key("work"), assetID: key("asset"), snapshotID: key("snapshot"), generationID: key("generation")}
	exec := func(q string, args ...any) { t.Helper(); if _, err := db.ExecContext(ctx, q, args...); err != nil { t.Fatal(err) } }
	if err := db.QueryRow(`INSERT INTO users(username,password_hash,role,can_train_image_lora,can_use_quick_generation,can_use_advanced_generation_settings,can_generate_text_to_image) VALUES($1,'fixture','user',true,true,true,true) RETURNING id`, key("user")).Scan(&f.userID); err != nil { t.Fatal(err) }
	jobID := key("training")
	job, err := f.repo.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: jobID, RequestID: jobID, UserID: f.userID, ProfileID: "fixture", Family: "krea2", BaseModel: "fixture", Name: "fixture", OutputName: "fixture", TriggerWord: "fixture", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 42, SampleCount: 5, DatasetBytes: 1, DatasetPath: "synthetic"})
	if err != nil { t.Fatal(err) }
	exec(`INSERT INTO lora_dataset_snapshots(id,user_id,name,revision,manifest_cipher,manifest_hash,image_count,size_bytes) VALUES($1,$2,'fixture',1,$3,$4,1,1)`, f.snapshotID, f.userID, []byte("synthetic"), hash)
	exec(`INSERT INTO lora_dataset_assets(id,user_id,name,content_hash,mime_type,size_bytes,width,height) VALUES($1,$2,'fixture',$3,'image/png',1,256,256)`, f.assetID, f.userID, hash)
	exec(`INSERT INTO lora_dataset_asset_refs(asset_id,snapshot_id) VALUES($1,$2)`, f.assetID, f.snapshotID)
	exec(`UPDATE lora_training_jobs SET state='completed',dataset_snapshot_id=$2,dataset_snapshot_hash=$3 WHERE id=$1`, job.ID, f.snapshotID, hash)
	modelID := "synthetic-model"
	modelHash := sha256.Sum256([]byte(modelID)); modelDigest := hex.EncodeToString(modelHash[:])
	if err := db.QueryRow(`INSERT INTO lora_auto_verifications(training_job_id,user_id,model_id,model_sha256,config_sha256,state) VALUES($1,$2,$3,$4,$5,'running') RETURNING id`, job.ID, f.userID, modelID, modelDigest, hash).Scan(&f.verificationID); err != nil { t.Fatal(err) }
	exec(`INSERT INTO lora_auto_verification_plans(training_job_id,user_id,image_limit,plan_cipher,plan_sha256) VALUES($1,$2,3,$3,$4)`, job.ID, f.userID, []byte("synthetic"), hash)
	batchPublic, requestID := key("batch"), key("request")
	exec(`INSERT INTO lora_auto_verification_model_plans(training_job_id,model_sha256,model_id,plan_cipher,plan_sha256,request_id,batch_id,image_count,state) VALUES($1,$2,$3,$4,$5,$6,$7,2,'submitted')`, job.ID, modelDigest, modelID, []byte("synthetic"), hash, requestID, batchPublic)
	var batchID, generationID, eventID int64
	if err := db.QueryRow(`INSERT INTO generation_batches(public_id,user_id,request_id,template_id,workflow_id,model_name,experiment_mode,total_count) VALUES($1,$2,$3,'text-to-image','fixture','fixture','lora_verification',2) RETURNING id`, batchPublic, f.userID, requestID).Scan(&batchID); err != nil { t.Fatal(err) }
	exec(`INSERT INTO lora_verifications(batch_id,user_id,training_job_id,training_public_id,training_name,family,profile_sha256,artifact_name,artifact_bytes,artifact_sha256,training_provenance,dataset_snapshot_id,dataset_snapshot_hash,model_id,request_sha256,plan_cipher) VALUES($1,$2,$3,$4,'fixture','krea2',$5,'fixture',1,$5,'{}'::jsonb,$6,$5,$7,$5,$8)`, batchID, f.userID, job.ID, jobID, hash, f.snapshotID, modelID, []byte("synthetic"))
	if err := db.QueryRow(`INSERT INTO generation_jobs(public_id,user_id,request_id,batch_id,batch_position,state) VALUES($1,$2,$3,$4,1,'completed') RETURNING id`, f.generationID, f.userID, key("generation-request"), batchID).Scan(&generationID); err != nil { t.Fatal(err) }
	exec(`INSERT INTO lora_verification_members(batch_id,position,job_id,job_public_id,case_index,variant_index,seed,weight) VALUES($1,1,$2,$3,0,1,42,'0.5')`, batchID, generationID, f.generationID)
	if err := db.QueryRow(`INSERT INTO content_events(user_id,service,kind,prompt_cipher,response_cipher,metadata_cipher,generation_job_id) VALUES($1,'comfyui','comfyui_prompt',$2,$2,$2,$3) RETURNING id`, f.userID, []byte("synthetic"), generationID).Scan(&eventID); err != nil { t.Fatal(err) }
	if err := db.QueryRow(`INSERT INTO content_media(event_id,media_type,mime_type,original_name,payload_cipher,size_bytes,content_hash) VALUES($1,'image','image/png','fixture.png',$2,1,$3) RETURNING id`, eventID, []byte("synthetic"), hash).Scan(&f.mediaID); err != nil { t.Fatal(err) }
	resource := key("resource")
	exec(`INSERT INTO gpu_resources(id) VALUES($1)`, resource)
	exec(`INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,state,phase,lease_token,lease_until) VALUES($1,$2,'lora_auto_verification',$3,$4,'held','reserved','synthetic-lease',now()+interval '5 minutes')`, f.workID, resource, fmt.Sprintf("lora-auto-verification:%d", f.verificationID), f.userID)
	f.source = store.AutoVerificationInferenceSource{TrainingID:jobID, BatchID:batchPublic, ModelID:modelID, WorkflowID:"fixture", Family:"krea2", SnapshotID: f.snapshotID, SnapshotSHA256: hash, GenerationJobID: f.generationID, MediaID: f.mediaID, MediaSHA256: hash, Assets: []store.AutoVerificationSourceAsset{{ID: f.assetID, SHA256: hash}}}
	executorID := sha256.Sum256([]byte("executor-" + suffix))
	executorToken := sha256.Sum256([]byte("token-" + suffix))
	f.executor = domain.GPUInferenceExecutor{ID: hex.EncodeToString(executorID[:]), Token: hex.EncodeToString(executorToken[:]), Generation: 1}
	if err := f.repo.RegisterOwnedInferenceExecutor(ctx, f.executor); err != nil { t.Fatal(err) }
	input := domain.GPUInference{ID: f.workID, LeaseToken: "synthetic-lease", RequestHash: hash, RequestCipher: []byte("synthetic-cipher"), TimeoutMS: 60000}
	if submit { if _, err := f.repo.SubmitAutoVerificationGPUInference(ctx, input, f.verificationID, f.userID, 0, []byte("synthetic-metadata"), []byte("synthetic-receipt"), f.source); err != nil { t.Fatal(err) } }
	return f
}

func TestAutoVerificationClaimSourcesIntegration(t *testing.T) {
	db := autoClaimDB(t)
	ctx := context.Background()
	for _, tc := range []struct { name string; mutate func(*testing.T, *autoClaimFixture) }{
		{"success", nil},
		{"revoked", func(t *testing.T, f *autoClaimFixture) { if _, err := f.db.Exec(`UPDATE users SET can_train_image_lora=false WHERE id=$1`, f.userID); err != nil { t.Fatal(err) } }},
		{"removed_asset", func(t *testing.T, f *autoClaimFixture) { if _, err := f.db.Exec(`DELETE FROM lora_dataset_asset_refs WHERE asset_id=$1 AND snapshot_id=$2`, f.assetID, f.snapshotID); err != nil { t.Fatal(err) } }},
		{"removed_snapshot", func(t *testing.T, f *autoClaimFixture) { if _, err := f.db.Exec(`DELETE FROM lora_dataset_snapshots WHERE id=$1`, f.snapshotID); err != nil { t.Fatal(err) } }},
		{"changed_asset_hash", func(t *testing.T, f *autoClaimFixture) { if _, err := f.db.Exec(`UPDATE lora_dataset_assets SET content_hash=$2 WHERE id=$1`, f.assetID, strings.Repeat("b", 64)); err != nil { t.Fatal(err) } }},
		{"removed_output", func(t *testing.T, f *autoClaimFixture) { if _, err := f.db.Exec(`DELETE FROM content_media WHERE id=$1`, f.mediaID); err != nil { t.Fatal(err) } }},
		{"changed_output_hash", func(t *testing.T, f *autoClaimFixture) { if _, err := f.db.Exec(`UPDATE content_media SET content_hash=$2 WHERE id=$1`, f.mediaID, strings.Repeat("b", 64)); err != nil { t.Fatal(err) } }},
		{"changed_output_owner", func(t *testing.T, f *autoClaimFixture) { var other int64; if err := f.db.QueryRow(`INSERT INTO users(username,password_hash,role) VALUES($1,'fixture','user') RETURNING id`, "other-"+f.workID).Scan(&other); err != nil { t.Fatal(err) }; if _, err := f.db.Exec(`UPDATE content_events SET user_id=$2 WHERE id=(SELECT event_id FROM content_media WHERE id=$1)`, f.mediaID, other); err != nil { t.Fatal(err) } }},
		{"cancelled", func(t *testing.T, f *autoClaimFixture) { if _, err := f.db.Exec(`UPDATE gpu_inference_requests SET cancel_requested=true WHERE id=$1`, f.workID); err != nil { t.Fatal(err) } }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAutoClaimFixture(t, db)
			if tc.mutate != nil { tc.mutate(t, f) }
			job, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, "synthetic-run", f.executor)
			if err != nil { t.Fatal(err) }
			want := "not_dispatched"; if tc.mutate == nil { want = "running" }
			if job.State != want { t.Fatalf("state=%q want %q", job.State, want) }
			if tc.mutate == nil {
				if job.ExecutorID != f.executor.ID || job.RunToken != "synthetic-run" || string(job.RequestCipher) != "synthetic-cipher" { t.Fatal("claim identity or request mismatch") }
				binding, err := f.repo.AutoVerificationInference(ctx, f.userID, f.verificationID)
				if err != nil || binding.WorkID != f.workID || len(binding.Source.Assets) != 1 || binding.Source.Assets[0].ID != f.assetID { t.Fatalf("recovery binding=%+v error=%v", binding, err) }
			} else if job.CompletionCode != "request_not_dispatched" || len(job.RequestCipher) != 0 {
				t.Fatal("rejected request was not fenced and redacted")
			}
		})
	}
	t.Run("revocation_before_claim", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		tx, err := db.BeginTx(ctx, nil); if err != nil { t.Fatal(err) }; defer tx.Rollback()
		if _, err := tx.Exec(`UPDATE users SET can_train_image_lora=false WHERE id=$1`, f.userID); err != nil { t.Fatal(err) }
		type answer struct { job domain.GPUInference; err error }; result := make(chan answer, 1)
		raceCtx, cancel := context.WithTimeout(ctx, 10*time.Second); defer cancel()
		go func() { job, _, _, err := f.repo.ClaimOwnedAutoVerification(raceCtx, f.workID, "race-run", f.executor); result <- answer{job, err} }()
		if err := tx.Commit(); err != nil { t.Fatal(err) }
		select { case got := <-result: if got.err != nil || got.job.State != "not_dispatched" { t.Fatalf("race state=%q error=%v", got.job.State, got.err) }; case <-time.After(10*time.Second): t.Fatal("claim blocked") }
	})
	t.Run("concurrent_claim", func(t *testing.T) {
		f := newAutoClaimFixture(t, db)
		type answer struct { job domain.GPUInference; err error }
		var wg sync.WaitGroup; wg.Add(2); results := make(chan answer, 2)
		for i := 0; i < 2; i++ { go func(i int) { defer wg.Done(); job, _, _, err := f.repo.ClaimOwnedAutoVerification(ctx, f.workID, fmt.Sprintf("race-token-%d", i), f.executor); results <- answer{job, err} }(i) }
		wg.Wait(); close(results)
		running := 0; for result := range results { if result.err != nil && result.err != store.ErrGPUWorkConflict { t.Fatal(result.err) }; if result.err == nil && result.job.State == "running" { running++ } }
		if running != 1 { t.Fatalf("got %d successful claims", running) }
	})
}
