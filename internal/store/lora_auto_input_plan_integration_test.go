package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lib/pq"
)

func applyAutoInputTestMigration(t *testing.T, db *sql.DB, filename string, wantVersion int) {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("migration path")
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join(filepath.Dir(file), "..", "database", filename), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	version, applied := 0, 0
	ast.Inspect(parsed, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			return true
		}
		if key.Name == "version" {
			lit, ok := kv.Value.(*ast.BasicLit)
			if ok {
				version, _ = strconv.Atoi(lit.Value)
			}
		}
		if key.Name != "statements" {
			return true
		}
		list, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			t.Fatal("migration statements")
		}
		for _, element := range list.Elts {
			literal, ok := element.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				t.Fatal("migration literal")
			}
			statement, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(statement); err != nil {
				t.Fatalf("migration %d: %v", wantVersion, err)
			}
			applied++
		}
		return true
	})
	if version != wantVersion || applied == 0 {
		t.Fatal("wrong migration")
	}
}

func TestLoraAutoInputPlanCrashOwnershipRetentionIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_LORA_AUTO_INPUT_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated local TEST_LORA_AUTO_INPUT_DATABASE_URL not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "test_") {
		t.Fatal("requires local synthetic test_ database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	schema := fmt.Sprintf("lora_input_test_%d", time.Now().UnixNano())
	quoted := pq.QuoteIdentifier(schema)
	if _, err = root.ExecContext(ctx, `CREATE SCHEMA `+quoted); err != nil {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		`CREATE TABLE users(id bigint PRIMARY KEY,role text,disabled boolean,account_expires_at timestamptz,can_train_image_lora boolean,can_use_quick_generation boolean,can_use_advanced_generation_settings boolean,can_generate_image_to_image boolean)`,
		`CREATE TABLE lora_training_jobs(id bigint PRIMARY KEY,public_id text,user_id bigint,state text,family text,deletion_pending boolean,dataset_snapshot_id text,dataset_snapshot_hash text)`,
		`CREATE TABLE lora_auto_verification_plans(training_job_id bigint,user_id bigint,catalog_sha256 text,catalog_cipher bytea,image_limit integer,eligible_count integer)`,
		`CREATE TABLE lora_dataset_snapshots(id text PRIMARY KEY,user_id bigint,manifest_hash text,manifest_cipher bytea)`,
		`CREATE TABLE lora_dataset_assets(id text PRIMARY KEY,user_id bigint,content_hash text,size_bytes bigint,mime_type text)`,
		`CREATE TABLE lora_dataset_asset_refs(snapshot_id text,asset_id text)`,
		`CREATE TABLE comfy_input_assets(id text PRIMARY KEY,user_id bigint,filename text,subfolder text,storage_type text DEFAULT 'input',size_bytes bigint,content_hash text,state text,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),expires_at timestamptz,cleanup_retry_at timestamptz DEFAULT now(),cleanup_attempts integer DEFAULT 0,cleanup_last_outcome text DEFAULT '',cleanup_last_attempt_at timestamptz)`,
		`CREATE TABLE comfy_storage_operations(state text,selection jsonb)`,
		`CREATE TABLE generation_jobs(id bigint PRIMARY KEY,public_id text,batch_id bigint,user_id bigint,state text,input_references_verified boolean,submission_started_at timestamptz,prompt_id text,submission_rejected_at timestamptz,resources_released_at timestamptz)`,
		`CREATE TABLE generation_input_references(job_id bigint,input_id text,input_name text)`,
		`CREATE TABLE generation_postprocess_inputs(input_id text,job_id bigint,cleanup_blocked boolean)`,
		`CREATE TABLE generation_batches(id bigint,public_id text,request_id text,user_id bigint,experiment_mode text,total_count integer)`,
		`CREATE TABLE lora_verifications(batch_id bigint,user_id bigint,training_job_id bigint,model_id text,request_sha256 text,dataset_snapshot_id text,dataset_snapshot_hash text)`,
		`CREATE TABLE lora_auto_verification_model_plans(training_job_id bigint,model_id text,batch_id text,request_id text,plan_sha256 text,image_count integer,state text,model_sha256 text,plan_cipher bytea,reason text NOT NULL DEFAULT '',created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(training_job_id,model_sha256),UNIQUE(request_id),UNIQUE(batch_id))`,
		`CREATE TABLE lora_verification_members(batch_id bigint,job_id bigint,job_public_id text)`,
		`CREATE TABLE lora_auto_verifications(id bigint,training_job_id bigint)`,
		`CREATE TABLE gpu_work(id text,kind text,job_key text,state text,phase text,external_id text)`,
		`CREATE TABLE gpu_inference_requests(id text,state text,completion_code text)`,
		`CREATE TABLE gpu_work_events(work_id text,state text,code text)`,
		`CREATE TABLE gpu_executor_permits(work_id text,state text)`,
		`CREATE FUNCTION lora_deletion_gpu_active(training_id bigint) RETURNS boolean LANGUAGE sql AS $$ SELECT false $$`,
		`INSERT INTO users VALUES(1,'user',false,NULL,true,true,true,true),(2,'user',false,NULL,true,true,true,true)`,
	} {
		exec(statement)
	}
	applyAutoInputTestMigration(t, db, "lora_auto_input_plan_migration.go", 113)
	applyAutoInputTestMigration(t, db, "lora_auto_budget_migration.go", 116)
	applyAutoInputTestMigration(t, db, "lora_auto_budget_schedule_migration.go", 119)
	job, snapshot, asset := "synthetic-job-000001", "synthetic-snapshot-01", "synthetic-asset-0001"
	hash, catalogHash := strings.Repeat("a", 64), strings.Repeat("b", 64)
	exec(`INSERT INTO lora_training_jobs VALUES(10,$1,1,'completed','flux2-klein',false,$2,$3)`, job, snapshot, hash)
	exec(`INSERT INTO lora_auto_verification_plans VALUES(10,1,$1,$2,2,2)`, catalogHash, []byte("catalog"))
	exec(`INSERT INTO lora_dataset_snapshots VALUES($1,1,$2,$3)`, snapshot, hash, []byte("manifest"))
	exec(`INSERT INTO lora_dataset_assets VALUES($1,1,$2,123,'image/png')`, asset, hash)
	exec(`INSERT INTO lora_dataset_asset_refs VALUES($1,$2)`, snapshot, asset)
	input := LoraAutoInputPlan{UserID: 1, JobID: job, ModelID: "synthetic-model", SnapshotID: snapshot, SnapshotSHA256: hash, CatalogSHA256: catalogHash, ImageID: "synthetic-image-0001", AssetID: asset, AssetSHA256: hash, InputID: strings.Repeat("d", 64), Subfolder: "gateway/synthetic-owner", RequestID: "synthetic-request-001", BatchID: "synthetic-batch-00001", SizeBytes: 123}
	input.Filename = "gateway-" + input.InputID + ".png"
	quota := ComfyInputQuota{UserBytes: 246, GlobalBytes: 246, UserFiles: 2, GlobalFiles: 2}
	repo := New(db)
	slots := []LoraAutoBudgetSlot{
		{ModelID: input.ModelID, RequestID: input.RequestID, BatchID: input.BatchID, RequestSHA256: hash, ImageCount: 2},
		{ModelID: "synthetic-model-two", RequestID: "synthetic-request-002", BatchID: "synthetic-batch-00002", RequestSHA256: hash, ImageCount: 2},
	}
	if got, created, err := repo.FreezeLoraAutoBudgetSchedule(ctx, 1, job, catalogHash, []byte("catalog"), slots); err != nil || !created || len(got) != 2 || got[0].State != "reserved" || got[1].State != "budget_exhausted" {
		t.Fatal("budget schedule", got, created, err)
	}
	if got, created, err := New(db).FreezeLoraAutoBudgetSchedule(ctx, 1, job, catalogHash, []byte("catalog"), slots); err != nil || created || len(got) != 2 {
		t.Fatal("budget schedule replay", got, created, err)
	}
	changedSlots := append([]LoraAutoBudgetSlot(nil), slots...)
	changedSlots[0].RequestSHA256 = strings.Repeat("c", 64)
	if _, _, err := repo.FreezeLoraAutoBudgetSchedule(ctx, 1, job, catalogHash, []byte("catalog"), changedSlots); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("changed schedule accepted", err)
	}
	if _, _, err := repo.FreezeLoraAutoBudgetSchedule(ctx, 2, job, catalogHash, []byte("catalog"), slots); err == nil {
		t.Fatal("foreign schedule accepted")
	}
	if changed, err := repo.SetLoraAutoBudgetSlotFailure(ctx, 1, job, input.ModelID, false); err != nil || !changed {
		t.Fatal("record pre-upload failure", changed, err)
	}
	if changed, err := repo.SetLoraAutoBudgetSlotFailure(ctx, 1, job, input.ModelID, false); err != nil || changed {
		t.Fatal("failure replay", changed, err)
	}
	if _, err := repo.SetLoraAutoBudgetSlotFailure(ctx, 2, job, input.ModelID, true); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("foreign retry accepted", err)
	}
	if changed, err := repo.SetLoraAutoBudgetSlotFailure(ctx, 1, job, input.ModelID, true); err != nil || !changed {
		t.Fatal("explicit retry", changed, err)
	}
	if _, err := repo.SetLoraAutoBudgetSlotFailure(ctx, 1, job, slots[1].ModelID, true); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("exhausted retry accepted", err)
	}
	scheduleJob := "synthetic-schedule-job"
	exec(`INSERT INTO lora_training_jobs VALUES(16,$1,1,'completed','flux2-klein',false,$2,$3)`, scheduleJob, snapshot, hash)
	exec(`INSERT INTO lora_auto_verification_plans VALUES(16,1,$1,$2,3,2)`, catalogHash, []byte("catalog"))
	racing := append([]LoraAutoBudgetSlot(nil), slots...)
	racing[0].RequestID, racing[0].BatchID = "schedule-request-001", "schedule-batch-00001"
	racing[1].RequestID, racing[1].BatchID = "schedule-request-002", "schedule-batch-00002"
	type scheduleResult struct {
		slots   []LoraAutoBudgetSlot
		created bool
		err     error
	}
	schedules := make(chan scheduleResult, 2)
	for i := 0; i < 2; i++ {
		go func() {
			got, created, err := New(db).FreezeLoraAutoBudgetSchedule(ctx, 1, scheduleJob, catalogHash, []byte("catalog"), racing)
			schedules <- scheduleResult{got, created, err}
		}()
	}
	createdCount := 0
	for i := 0; i < 2; i++ {
		got := <-schedules
		if got.err != nil || len(got.slots) != 2 || got.slots[0].State != "reserved" || got.slots[1].State != "budget_exhausted" {
			t.Fatal("schedule race", got)
		}
		if got.created {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatal("schedule creation grants", createdCount)
	}
	if changed, err := New(db).SetLoraAutoBudgetSlotFailure(ctx, 1, scheduleJob, racing[0].ModelID, false); err != nil || !changed {
		t.Fatal("schedule failure", changed, err)
	}
	if got, created, err := New(db).FreezeLoraAutoBudgetSchedule(ctx, 1, scheduleJob, catalogHash, []byte("catalog"), racing); err != nil || created || len(got) != 2 || got[0].State != "failed" || got[1].State != "budget_exhausted" {
		t.Fatal("failure restart budget", got, created, err)
	}
	if _, _, err := repo.ReserveLoraAutoBudget(ctx, 1, scheduleJob, racing[0].ModelID, hash, 2); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("failed schedule bypassed by ledger", err)
	}
	if ok, err := repo.BeginLoraAutoInputUpload(ctx, 1, scheduleJob, racing[0].ModelID); err != nil || ok {
		t.Fatal("failed schedule bypassed by upload", ok, err)
	}
	if _, _, err := repo.CreateLoraAutoInputPlan(ctx, input, []byte("changed-manifest"), catalogHash, []byte("catalog"), quota); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("changed manifest accepted", err)
	}
	if _, _, err := repo.CreateLoraAutoInputPlan(ctx, input, []byte("manifest"), catalogHash, []byte("changed-catalog"), quota); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("changed catalog accepted", err)
	}
	limited := quota
	limited.UserBytes = 122
	if _, _, err := repo.CreateLoraAutoInputPlan(ctx, input, []byte("manifest"), catalogHash, []byte("catalog"), limited); !errors.Is(err, ErrComfyInputUserQuota) {
		t.Fatal("quota bypass", err)
	}
	if _, created, err := repo.CreateLoraAutoInputPlan(ctx, input, []byte("manifest"), catalogHash, []byte("catalog"), quota); err != nil || !created {
		t.Fatal("create", created, err)
	}
	if _, created, err := New(db).CreateLoraAutoInputPlan(ctx, input, []byte("manifest"), catalogHash, []byte("catalog"), quota); err != nil || created {
		t.Fatal("replay", created, err)
	}
	unreservedModel := AutoVerificationModelPlan{ModelID: input.ModelID, PlanSHA256: hash, PlanCipher: []byte("synthetic-model-cipher"), RequestID: input.RequestID, BatchID: input.BatchID, State: "prepared", ImageCount: 2}
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, unreservedModel, catalogHash, []byte("catalog")); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("model without budget accepted", err)
	}
	foreign := input
	foreign.UserID = 2
	if _, _, err := repo.CreateLoraAutoInputPlan(ctx, foreign, []byte("manifest"), catalogHash, []byte("catalog"), quota); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("foreign", err)
	}
	changed := input
	changed.AssetSHA256 = strings.Repeat("c", 64)
	if _, _, err := repo.CreateLoraAutoInputPlan(ctx, changed, []byte("manifest"), catalogHash, []byte("catalog"), quota); err == nil {
		t.Fatal("changed asset accepted")
	}
	if ok, err := repo.BeginLoraAutoInputUpload(ctx, 1, job, input.ModelID); err != nil || ok {
		t.Fatal("upload without budget", ok, err)
	}
	otherInput := input
	otherInput.ModelID = "synthetic-model-two"
	otherInput.InputID = strings.Repeat("e", 64)
	otherInput.Filename = "gateway-" + otherInput.InputID + ".png"
	otherInput.RequestID, otherInput.BatchID = "synthetic-request-002", "synthetic-batch-00002"
	if _, created, err := repo.CreateLoraAutoInputPlan(ctx, otherInput, []byte("manifest"), catalogHash, []byte("catalog"), quota); err != nil || !created {
		t.Fatal("second input", created, err)
	}
	type outcome struct {
		plan        LoraAutoInputPlan
		reservation LoraAutoBudgetReservation
		err         error
	}
	reservations := make(chan outcome, 2)
	for _, candidate := range []LoraAutoInputPlan{input, otherInput} {
		go func(p LoraAutoInputPlan) {
			r, _, e := New(db).ReserveLoraAutoBudget(ctx, 1, job, p.ModelID, hash, 2)
			reservations <- outcome{p, r, e}
		}(candidate)
	}
	var exhausted LoraAutoInputPlan
	allocated, rejected := 0, 0
	for i := 0; i < 2; i++ {
		o := <-reservations
		if o.err != nil {
			t.Fatal("budget race", o.err)
		}
		switch o.reservation.State {
		case "reserved":
			input = o.plan
			allocated++
		case "budget_exhausted":
			exhausted = o.plan
			rejected++
		default:
			t.Fatal("unexpected budget state", o.reservation.State)
		}
	}
	if allocated != 1 || rejected != 1 {
		t.Fatal("budget overallocated", allocated, rejected)
	}
	if r, created, err := New(db).ReserveLoraAutoBudget(ctx, 1, job, input.ModelID, hash, 2); err != nil || created || r.State != "reserved" {
		t.Fatal("reserved replay", r, created, err)
	}
	unuploadedModel := AutoVerificationModelPlan{ModelID: input.ModelID, PlanSHA256: hash, PlanCipher: []byte("synthetic-model-cipher"), RequestID: input.RequestID, BatchID: input.BatchID, State: "prepared", ImageCount: 2}
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, unuploadedModel, catalogHash, []byte("catalog")); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("unuploaded model accepted", err)
	}
	if _, _, err := repo.ReserveLoraAutoBudget(ctx, 2, job, input.ModelID, hash, 2); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("foreign budget", err)
	}
	if _, _, err := repo.ReserveLoraAutoBudget(ctx, 1, job, input.ModelID, strings.Repeat("c", 64), 2); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("changed digest reservation", err)
	}
	if ok, err := repo.BeginLoraAutoInputUpload(ctx, 1, job, exhausted.ModelID); err != nil || ok {
		t.Fatal("exhausted upload", ok, err)
	}
	if due, err := repo.ExpiredComfyInputAssets(ctx, 10); err != nil || len(due) != 1 || due[0].ID != exhausted.InputID {
		t.Fatal("exhausted input cleanup", due, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM comfy_input_assets WHERE id=$1`, exhausted.InputID); err != nil {
		t.Fatal(err)
	}
	if r, created, err := New(db).ReserveLoraAutoBudget(ctx, 1, job, exhausted.ModelID, hash, 2); err != nil || created || r.State != "budget_exhausted" {
		t.Fatal("exhausted replay", r, created, err)
	}
	if r, err := New(db).LoraAutoExhaustedBudget(ctx, 1, job, exhausted.ModelID); err != nil || r.State != "budget_exhausted" || r.InputID != exhausted.InputID || r.CatalogSHA256 != catalogHash || r.RequestSHA256 != hash || r.ImageCount != 2 {
		t.Fatal("exhausted lookup after cleanup", r, err)
	}
	if _, err := New(db).LoraAutoExhaustedBudget(ctx, 2, job, exhausted.ModelID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("foreign exhausted lookup", err)
	}
	if _, err := New(db).LoraAutoExhaustedBudget(ctx, 1, job, input.ModelID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("reserved budget is not terminal", err)
	}
	exhaustedModel := AutoVerificationModelPlan{ModelID: exhausted.ModelID, PlanSHA256: hash, PlanCipher: []byte("synthetic-exhausted-cipher"), RequestID: exhausted.RequestID, BatchID: exhausted.BatchID, State: "prepared", ImageCount: 2}
	if saved, created, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, exhaustedModel, catalogHash, []byte("catalog")); err != nil || !created || saved.State != "budget_exhausted" || saved.Reason != "budget_exhausted" {
		t.Fatal("exhausted model after cleanup", saved, created, err)
	}
	if _, created, err := New(db).PrepareFluxAutoVerificationModel(ctx, 1, job, exhaustedModel, catalogHash, []byte("catalog")); err != nil || created {
		t.Fatal("exhausted model replay", created, err)
	}
	if _, err := repo.BeginFluxAutoVerificationSubmission(ctx, 1, job, exhausted.ModelID); err == nil {
		t.Fatal("exhausted model dispatched")
	}
	otherJob := "synthetic-job-000002"
	exec(`INSERT INTO lora_training_jobs VALUES(11,$1,1,'completed','flux2-klein',false,$2,$3)`, otherJob, snapshot, hash)
	exec(`INSERT INTO lora_auto_verification_plans VALUES(11,1,$1,$2,2,1)`, catalogHash, []byte("catalog"))
	cancelled := input
	cancelled.JobID, cancelled.ModelID = otherJob, "synthetic-cancel-model"
	cancelled.InputID = strings.Repeat("f", 64)
	cancelled.Filename = "gateway-" + cancelled.InputID + ".png"
	cancelled.RequestID, cancelled.BatchID = "synthetic-request-003", "synthetic-batch-00003"
	if _, created, err := repo.CreateLoraAutoInputPlan(ctx, cancelled, []byte("manifest"), catalogHash, []byte("catalog"), quota); err != nil || !created {
		t.Fatal("cancellation fixture", created, err)
	}
	if r, _, err := repo.ReserveLoraAutoBudget(ctx, 1, otherJob, cancelled.ModelID, hash, 2); err != nil || r.State != "reserved" {
		t.Fatal("cancel budget", r, err)
	}
	if ok, err := repo.CancelLoraAutoBudget(ctx, 1, otherJob, cancelled.ModelID); err != nil || !ok {
		t.Fatal("cancel before upload", ok, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_auto_input_plans SET state='reserved',terminal_reason='' WHERE input_id=$1`, cancelled.InputID); err == nil {
		t.Fatal("cancelled input reactivated")
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_auto_budget_reservations SET state='reserved' WHERE input_id=$1`, cancelled.InputID); err == nil {
		t.Fatal("cancelled budget reactivated")
	}
	if ok, err := New(db).CancelLoraAutoBudget(ctx, 1, otherJob, cancelled.ModelID); err != nil || ok {
		t.Fatal("cancel replay", ok, err)
	}
	if ok, err := repo.BeginLoraAutoInputUpload(ctx, 1, otherJob, cancelled.ModelID); err != nil || ok {
		t.Fatal("cancelled upload", ok, err)
	}
	if due, err := repo.ExpiredComfyInputAssets(ctx, 10); err != nil || len(due) != 1 || due[0].ID != cancelled.InputID {
		t.Fatal("cancelled input cleanup", due, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM comfy_input_assets WHERE id=$1`, cancelled.InputID); err != nil {
		t.Fatal(err)
	}
	if rows, err := New(db).ListCancelledLoraAutoInputs(ctx, 1, otherJob); err != nil || len(rows) != 1 || rows[0].ModelID != cancelled.ModelID || rows[0].InputID != cancelled.InputID || rows[0].RequestID != cancelled.RequestID || rows[0].CatalogSHA256 != catalogHash {
		t.Fatal("cancelled tombstone after retention", rows, err)
	}
	if rows, err := New(db).ListCancelledLoraAutoInputs(ctx, 2, otherJob); err != nil || len(rows) != 0 {
		t.Fatal("foreign cancellation disclosed", rows, err)
	}
	if rows, err := New(db).ListCancelledLoraAutoInputs(ctx, 1, job); err != nil || len(rows) != 0 {
		t.Fatal("exhaustion is not cancellation", rows, err)
	}
	if r, created, err := New(db).ReserveLoraAutoBudget(ctx, 1, otherJob, cancelled.ModelID, hash, 2); err != nil || created || r.State != "cancelled" {
		t.Fatal("cancel replay after cleanup", r, created, err)
	}
	if ok, err := New(db).CancelLoraAutoBudget(ctx, 1, otherJob, cancelled.ModelID); err != nil || ok {
		t.Fatal("cancel after cleanup", ok, err)
	}
	beforeBudgetJob := "synthetic-job-000003"
	exec(`INSERT INTO lora_training_jobs VALUES(12,$1,1,'completed','flux2-klein',false,$2,$3)`, beforeBudgetJob, snapshot, hash)
	exec(`INSERT INTO lora_auto_verification_plans VALUES(12,1,$1,$2,2,1)`, catalogHash, []byte("catalog"))
	beforeBudget := cancelled
	beforeBudget.JobID, beforeBudget.ModelID = beforeBudgetJob, "synthetic-before-budget"
	beforeBudget.InputID = strings.Repeat("9", 64)
	beforeBudget.Filename = "gateway-" + beforeBudget.InputID + ".png"
	beforeBudget.RequestID, beforeBudget.BatchID = "synthetic-request-004", "synthetic-batch-00004"
	if _, created, err := repo.CreateLoraAutoInputPlan(ctx, beforeBudget, []byte("manifest"), catalogHash, []byte("catalog"), quota); err != nil || !created {
		t.Fatal("before-budget fixture", created, err)
	}
	if ok, err := repo.CancelLoraAutoBudget(ctx, 1, beforeBudgetJob, beforeBudget.ModelID); err != nil || !ok {
		t.Fatal("cancel before budget", ok, err)
	}
	if ok, err := repo.BeginLoraAutoInputUpload(ctx, 1, beforeBudgetJob, beforeBudget.ModelID); err != nil || ok {
		t.Fatal("cancelled before budget uploaded", ok, err)
	}
	if due, err := repo.ExpiredComfyInputAssets(ctx, 10); err != nil || len(due) != 1 || due[0].ID != beforeBudget.InputID {
		t.Fatal("before-budget cleanup", due, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM comfy_input_assets WHERE id=$1`, beforeBudget.InputID); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.CancelLoraAutoBudget(ctx, 1, beforeBudgetJob, beforeBudget.ModelID); err != nil || ok {
		t.Fatal("cancel before budget replay", ok, err)
	}
	raceJob := "synthetic-job-000004"
	exec(`INSERT INTO lora_training_jobs VALUES(13,$1,1,'completed','flux2-klein',false,$2,$3)`, raceJob, snapshot, hash)
	exec(`INSERT INTO lora_auto_verification_plans VALUES(13,1,$1,$2,2,1)`, catalogHash, []byte("catalog"))
	raceInput := beforeBudget
	raceInput.JobID, raceInput.ModelID = raceJob, "synthetic-transition-race"
	raceInput.InputID = strings.Repeat("8", 64)
	raceInput.Filename = "gateway-" + raceInput.InputID + ".png"
	raceInput.RequestID, raceInput.BatchID = "synthetic-request-005", "synthetic-batch-00005"
	if _, created, err := repo.CreateLoraAutoInputPlan(ctx, raceInput, []byte("manifest"), catalogHash, []byte("catalog"), quota); err != nil || !created {
		t.Fatal("race fixture", created, err)
	}
	if r, _, err := repo.ReserveLoraAutoBudget(ctx, 1, raceJob, raceInput.ModelID, hash, 2); err != nil || r.State != "reserved" {
		t.Fatal("race budget", r, err)
	}
	type transition struct {
		kind    string
		changed bool
		err     error
	}
	transitions := make(chan transition, 2)
	go func() {
		changed, err := New(db).BeginLoraAutoInputUpload(ctx, 1, raceJob, raceInput.ModelID)
		transitions <- transition{"begin", changed, err}
	}()
	go func() {
		changed, err := New(db).CancelLoraAutoBudget(ctx, 1, raceJob, raceInput.ModelID)
		transitions <- transition{"cancel", changed, err}
	}()
	firstTransition, secondTransition := <-transitions, <-transitions
	beginTransition, cancelTransition := firstTransition, secondTransition
	if beginTransition.kind != "begin" {
		beginTransition, cancelTransition = cancelTransition, beginTransition
	}
	if beginTransition.err != nil || (beginTransition.changed && !errors.Is(cancelTransition.err, ErrAutoVerificationConflict)) || (!beginTransition.changed && (cancelTransition.err != nil || !cancelTransition.changed)) {
		t.Fatalf("unsafe begin/cancel race: %+v %+v", beginTransition, cancelTransition)
	}
	if !beginTransition.changed {
		if due, err := repo.ExpiredComfyInputAssets(ctx, 10); err != nil || len(due) != 1 || due[0].ID != raceInput.InputID {
			t.Fatal("race cancellation cleanup", due, err)
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM comfy_input_assets WHERE id=$1`, raceInput.InputID); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE lora_dataset_snapshots SET manifest_cipher=$2 WHERE id=$1`, snapshot, []byte("changed"))
	if ok, err := repo.BeginLoraAutoInputUpload(ctx, 1, job, input.ModelID); err != nil || ok {
		t.Fatal("changed manifest dispatched", ok, err)
	}
	exec(`UPDATE lora_dataset_snapshots SET manifest_cipher=$2 WHERE id=$1`, snapshot, []byte("manifest"))
	if _, err := db.ExecContext(ctx, `UPDATE comfy_input_assets SET lora_auto_pin=false WHERE id=$1`, input.InputID); err == nil {
		t.Fatal("pin removed before batch")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM users WHERE id=1`); err == nil {
		t.Fatal("owner deleted with unresolved input")
	}
	if _, err := repo.LoraAutoInputPlan(ctx, 2, job, input.ModelID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("foreign lookup", err)
	}
	var wg sync.WaitGroup
	granted := make(chan bool, 2)
	failures := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := New(db).BeginLoraAutoInputUpload(ctx, 1, job, input.ModelID)
			granted <- ok
			failures <- err
		}()
	}
	wg.Wait()
	close(granted)
	close(failures)
	count := 0
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	for ok := range granted {
		if ok {
			count++
		}
	}
	if count != 1 {
		t.Fatal("upload attempt grants", count)
	}
	if ok, err := New(db).BeginLoraAutoInputUpload(ctx, 1, job, input.ModelID); err != nil || ok {
		t.Fatal("unknown retried", ok, err)
	}
	if input.ModelID == slots[0].ModelID {
		if _, err := repo.SetLoraAutoBudgetSlotFailure(ctx, 1, job, input.ModelID, false); !errors.Is(err, ErrAutoVerificationConflict) {
			t.Fatal("unknown upload marked retryable", err)
		}
	}
	if _, err := repo.CancelLoraAutoBudget(ctx, 1, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("unknown input cancellation", err)
	}
	if r, _, err := repo.ReserveLoraAutoBudget(ctx, 1, job, input.ModelID, hash, 2); err != nil || r.State != "reserved" {
		t.Fatal("unknown budget released", r, err)
	}
	exec(`UPDATE users SET disabled=true WHERE id=1`)
	if err := repo.CheckLoraAutoInputUpload(ctx, 1, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("revoked upload authorization", err)
	}
	exec(`UPDATE users SET disabled=false WHERE id=1`)
	if err := repo.CheckLoraAutoInputUpload(ctx, 1, job, input.ModelID); err != nil {
		t.Fatal("upload authorization", err)
	}
	exec(`UPDATE comfy_input_assets SET expires_at=now()-interval '1 minute' WHERE id=$1`, input.InputID)
	if due, err := repo.ExpiredComfyInputAssets(ctx, 10); err != nil || len(due) != 0 {
		t.Fatal("pinned input eligible for cleanup", due, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM comfy_input_assets WHERE id=$1`, input.InputID); err == nil {
		t.Fatal("pinned input deleted")
	}
	if err := repo.ConfirmLoraAutoInputUpload(ctx, 1, job, input.ModelID, input.InputID, strings.Repeat("f", 64), 123, time.Hour); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("mismatch confirmed", err)
	}
	exec(`UPDATE lora_dataset_snapshots SET manifest_cipher=$2 WHERE id=$1`, snapshot, []byte("changed"))
	if err := repo.ConfirmLoraAutoInputUpload(ctx, 1, job, input.ModelID, input.InputID, hash, 123, time.Hour); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("changed source confirmed", err)
	}
	exec(`UPDATE lora_dataset_snapshots SET manifest_cipher=$2 WHERE id=$1`, snapshot, []byte("manifest"))
	if err := repo.ConfirmLoraAutoInputUpload(ctx, 1, job, input.ModelID, input.InputID, hash, 123, time.Hour); err != nil {
		t.Fatal("confirm", err)
	}
	if _, err := repo.CancelLoraAutoBudget(ctx, 1, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("confirmed upload cancellation", err)
	}
	if err := New(db).ConfirmLoraAutoInputUpload(ctx, 1, job, input.ModelID, input.InputID, hash, 123, time.Hour); err != nil {
		t.Fatal("confirm replay", err)
	}
	exec(`UPDATE comfy_input_assets SET expires_at=now()-interval '1 minute' WHERE id=$1`, input.InputID)
	if err := repo.RefreshLoraAutoInputRetention(ctx, 2, job, input.ModelID, input.InputID, hash, 123, time.Hour); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("foreign refresh", err)
	}
	if err := repo.RefreshLoraAutoInputRetention(ctx, 1, job, input.ModelID, input.InputID, strings.Repeat("f", 64), 123, time.Hour); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("changed refresh", err)
	}
	exec(`INSERT INTO comfy_storage_operations(state,selection) VALUES('dispatching',jsonb_build_array(jsonb_build_object('key',$1::text)))`, "input:"+input.InputID)
	if err := repo.RefreshLoraAutoInputRetention(ctx, 1, job, input.ModelID, input.InputID, hash, 123, time.Hour); !errors.Is(err, ErrComfyStorageBusy) {
		t.Fatal("cleanup claim ignored", err)
	}
	exec(`DELETE FROM comfy_storage_operations`)
	if err := New(db).RefreshLoraAutoInputRetention(ctx, 1, job, input.ModelID, input.InputID, hash, 123, time.Hour); err != nil {
		t.Fatal("verified refresh", err)
	}
	var fresh bool
	if err := db.QueryRowContext(ctx, `SELECT expires_at>now() FROM comfy_input_assets WHERE id=$1`, input.InputID).Scan(&fresh); err != nil || !fresh {
		t.Fatal("input not refreshed", err)
	}
	if err := repo.CheckLoraAutoInputUpload(ctx, 1, job, input.ModelID); err != nil {
		t.Fatal("stored input authorization", err)
	}
	if err := repo.CheckLoraAutoInputUpload(ctx, 2, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("foreign input authorization", err)
	}
	model := AutoVerificationModelPlan{ModelID: input.ModelID, PlanSHA256: hash, PlanCipher: []byte("synthetic-model-cipher"), RequestID: input.RequestID, BatchID: input.BatchID, State: "prepared", ImageCount: 2}
	badModel := model
	badModel.PlanSHA256 = strings.Repeat("c", 64)
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, badModel, catalogHash, []byte("catalog")); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("wrong digest accepted", err)
	}
	badModel = model
	badModel.BatchID = "synthetic-wrong-batch"
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, badModel, catalogHash, []byte("catalog")); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("wrong batch accepted", err)
	}
	badModel = model
	badModel.ImageCount = 1
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, badModel, catalogHash, []byte("catalog")); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("wrong budget count accepted", err)
	}
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 2, job, model, catalogHash, []byte("catalog")); err == nil {
		t.Fatal("foreign model accepted")
	}
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, model, catalogHash, []byte("wrong")); err == nil {
		t.Fatal("changed catalog accepted")
	}
	exec(`UPDATE users SET disabled=true WHERE id=1`)
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, model, catalogHash, []byte("catalog")); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("revoked model preparation", err)
	}
	exec(`UPDATE users SET disabled=false WHERE id=1`)
	exec(`UPDATE comfy_input_assets SET expires_at=now()-interval '1 minute' WHERE id=$1`, input.InputID)
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, model, catalogHash, []byte("catalog")); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("expired input accepted", err)
	}
	if err := repo.RefreshLoraAutoInputRetention(ctx, 1, job, input.ModelID, input.InputID, hash, 123, time.Hour); err != nil {
		t.Fatal(err)
	}
	if saved, created, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, job, model, catalogHash, []byte("catalog")); err != nil || !created || saved.State != "prepared" {
		t.Fatal("prepare flux model", saved, created, err)
	}
	if _, created, err := New(db).PrepareFluxAutoVerificationModel(ctx, 1, job, model, catalogHash, []byte("catalog")); err != nil || created {
		t.Fatal("prepare flux replay", created, err)
	}
	exec(`UPDATE lora_auto_verification_model_plans SET plan_sha256=$2 WHERE training_job_id=10 AND model_sha256=$1`, autoModelHash(input.ModelID), strings.Repeat("c", 64))
	if _, err := repo.BeginFluxAutoVerificationSubmission(ctx, 1, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("mismatched model digest dispatched", err)
	}
	exec(`UPDATE lora_auto_verification_model_plans SET plan_sha256=$2 WHERE training_job_id=10 AND model_sha256=$1`, autoModelHash(input.ModelID), hash)
	exec(`UPDATE lora_auto_verification_plans SET catalog_cipher=$2 WHERE training_job_id=$1`, 10, []byte("changed"))
	if _, err := repo.BeginFluxAutoVerificationSubmission(ctx, 1, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("changed catalog dispatched", err)
	}
	exec(`UPDATE lora_auto_verification_plans SET catalog_cipher=$2 WHERE training_job_id=$1`, 10, []byte("catalog"))
	exec(`INSERT INTO comfy_storage_operations(state,selection) VALUES('dispatching',jsonb_build_array(jsonb_build_object('key',$1::text)))`, "input:"+input.InputID)
	if _, err := repo.BeginFluxAutoVerificationSubmission(ctx, 1, job, input.ModelID); !errors.Is(err, ErrComfyStorageBusy) {
		t.Fatal("claimed input dispatched", err)
	}
	exec(`DELETE FROM comfy_storage_operations`)
	exec(`UPDATE users SET disabled=true WHERE id=1`)
	if _, err := repo.BeginFluxAutoVerificationSubmission(ctx, 1, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("revoked submission accepted", err)
	}
	exec(`UPDATE users SET disabled=false WHERE id=1`)
	starts := make(chan transition, 2)
	for i := 0; i < 2; i++ {
		go func() {
			ok, err := New(db).BeginFluxAutoVerificationSubmission(ctx, 1, job, input.ModelID)
			starts <- transition{"begin", ok, err}
		}()
	}
	grants := 0
	for i := 0; i < 2; i++ {
		result := <-starts
		if result.err != nil {
			t.Fatal("begin flux race", result.err)
		}
		if result.changed {
			grants++
		}
	}
	if grants != 1 {
		t.Fatal("flux submission grants", grants)
	}
	if ok, err := New(db).BeginFluxAutoVerificationSubmission(ctx, 1, job, input.ModelID); err != nil || ok {
		t.Fatal("unknown re-dispatched", ok, err)
	}
	if _, err := repo.BeginFluxAutoVerificationSubmission(ctx, 2, job, input.ModelID); err == nil {
		t.Fatal("foreign begin accepted")
	}
	if err := repo.BindLoraAutoInputBatch(ctx, 1, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("unbound batch accepted", err)
	}
	exec(`INSERT INTO generation_batches VALUES(20,$1,$2,1,'lora_verification',2)`, input.BatchID, input.RequestID)
	exec(`INSERT INTO lora_verifications VALUES(20,1,10,$1,$2,$3,$4)`, input.ModelID, hash, snapshot, hash)
	exec(`INSERT INTO generation_jobs(id,public_id,batch_id,user_id,state,input_references_verified) VALUES(21,'synthetic-child-0001',20,1,'completed',true),(22,'synthetic-child-0002',20,1,'completed',true)`)
	exec(`INSERT INTO lora_verification_members VALUES(20,21,'synthetic-child-0001'),(20,22,'synthetic-child-0002')`)
	exec(`INSERT INTO generation_input_references VALUES(21,$1,$2)`, input.InputID, input.Subfolder+"/"+input.Filename)
	if err := repo.BindLoraAutoInputBatch(ctx, 1, job, input.ModelID); !errors.Is(err, ErrAutoVerificationConflict) {
		t.Fatal("incomplete batch accepted", err)
	}
	exec(`INSERT INTO generation_input_references VALUES(22,$1,$2)`, input.InputID, input.Subfolder+"/"+input.Filename)
	exec(`CREATE FUNCTION synthetic_reconcile_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic reconciliation failure'; END $$`)
	exec(`CREATE TRIGGER synthetic_reconcile_failure BEFORE UPDATE ON lora_auto_verification_model_plans FOR EACH ROW EXECUTE FUNCTION synthetic_reconcile_failure()`)
	if err := repo.BindLoraAutoInputBatch(ctx, 1, job, input.ModelID); err == nil {
		t.Fatal("synthetic commit failure ignored")
	}
	var inputState, budgetState string
	var pinned bool
	if err := db.QueryRowContext(ctx, `SELECT p.state,b.state,a.lora_auto_pin FROM lora_auto_input_plans p JOIN lora_auto_budget_reservations b ON b.input_id=p.input_id JOIN comfy_input_assets a ON a.id=p.input_id WHERE p.input_id=$1`, input.InputID).Scan(&inputState, &budgetState, &pinned); err != nil || inputState != "stored" || budgetState != "reserved" || !pinned {
		t.Fatalf("partial reconciliation survived rollback: %s %s %v %v", inputState, budgetState, pinned, err)
	}
	exec(`DROP TRIGGER synthetic_reconcile_failure ON lora_auto_verification_model_plans`)
	exec(`DROP FUNCTION synthetic_reconcile_failure()`)
	if err := repo.BindLoraAutoInputBatch(ctx, 1, job, input.ModelID); err != nil {
		t.Fatal("bind", err)
	}
	var modelState string
	if err := db.QueryRowContext(ctx, `SELECT state FROM lora_auto_verification_model_plans WHERE training_job_id=10 AND model_sha256=$1`, autoModelHash(input.ModelID)).Scan(&modelState); err != nil || modelState != "submitted" {
		t.Fatal("model reconciliation not atomic", modelState, err)
	}
	if err := New(db).BindLoraAutoInputBatch(ctx, 1, job, input.ModelID); err != nil {
		t.Fatal("bind replay", err)
	}
	if r, created, err := New(db).ReserveLoraAutoBudget(ctx, 1, job, input.ModelID, hash, 2); err != nil || created || r.State != "consumed" {
		t.Fatal("consumed budget replay", r, created, err)
	}
	exec(`UPDATE comfy_input_assets SET expires_at=now()-interval '1 minute' WHERE id=$1`, input.InputID)
	if due, err := repo.ExpiredComfyInputAssets(ctx, 10); err != nil || len(due) != 1 {
		t.Fatal("terminal input retention", due, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM comfy_input_assets WHERE id=$1`, input.InputID); err != nil {
		t.Fatal("terminal input delete", err)
	}
	if err := New(db).BindLoraAutoInputBatch(ctx, 1, job, input.ModelID); err != nil {
		t.Fatal("reconcile after input cleanup", err)
	}
	if saved, created, err := New(db).PrepareFluxAutoVerificationModel(ctx, 1, job, model, catalogHash, []byte("catalog")); err != nil || created || saved.State != "submitted" {
		t.Fatal("submitted model replay after cleanup", saved, created, err)
	}
	if _, _, err := repo.CreateLoraAutoInputPlan(ctx, input, []byte("manifest"), catalogHash, []byte("catalog"), quota); err == nil {
		t.Fatal("bound tombstone allowed a new upload")
	}
	// Simulate an already committed batch discovered after a restart while the
	// durable model still says prepared. No submission grant is issued.
	recoveryJob := "synthetic-job-000006"
	exec(`INSERT INTO lora_training_jobs VALUES(15,$1,1,'completed','flux2-klein',false,$2,$3)`, recoveryJob, snapshot, hash)
	exec(`INSERT INTO lora_auto_verification_plans VALUES(15,1,$1,$2,2,1)`, catalogHash, []byte("catalog"))
	recovery := input
	recovery.JobID, recovery.ModelID = recoveryJob, "synthetic-recovery-model"
	recovery.InputID = strings.Repeat("7", 64)
	recovery.Filename = "gateway-" + recovery.InputID + ".png"
	recovery.RequestID, recovery.BatchID = "synthetic-request-006", "synthetic-batch-00006"
	quota = ComfyInputQuota{UserBytes: 10000, GlobalBytes: 10000, UserFiles: 20, GlobalFiles: 20}
	if _, _, err := repo.CreateLoraAutoInputPlan(ctx, recovery, []byte("manifest"), catalogHash, []byte("catalog"), quota); err != nil {
		t.Fatal("recovery input", err)
	}
	if _, _, err := repo.ReserveLoraAutoBudget(ctx, 1, recoveryJob, recovery.ModelID, hash, 2); err != nil {
		t.Fatal("recovery budget", err)
	}
	if ok, err := repo.BeginLoraAutoInputUpload(ctx, 1, recoveryJob, recovery.ModelID); err != nil || !ok {
		t.Fatal("recovery upload grant", ok, err)
	}
	if err := repo.ConfirmLoraAutoInputUpload(ctx, 1, recoveryJob, recovery.ModelID, recovery.InputID, hash, 123, time.Hour); err != nil {
		t.Fatal("recovery upload confirm", err)
	}
	recoveryModel := AutoVerificationModelPlan{ModelID: recovery.ModelID, PlanSHA256: hash, PlanCipher: []byte("synthetic-model-cipher"), RequestID: recovery.RequestID, BatchID: recovery.BatchID, State: "prepared", ImageCount: 2}
	if _, _, err := repo.PrepareFluxAutoVerificationModel(ctx, 1, recoveryJob, recoveryModel, catalogHash, []byte("catalog")); err != nil {
		t.Fatal("recovery model", err)
	}
	exec(`INSERT INTO generation_batches VALUES(30,$1,$2,1,'lora_verification',2)`, recovery.BatchID, recovery.RequestID)
	exec(`INSERT INTO lora_verifications VALUES(30,1,15,$1,$2,$3,$4)`, recovery.ModelID, hash, snapshot, hash)
	exec(`INSERT INTO generation_jobs(id,public_id,batch_id,user_id,state,input_references_verified) VALUES(31,'synthetic-child-0003',30,1,'completed',true),(32,'synthetic-child-0004',30,1,'completed',true)`)
	exec(`INSERT INTO lora_verification_members VALUES(30,31,'synthetic-child-0003'),(30,32,'synthetic-child-0004')`)
	exec(`INSERT INTO generation_input_references VALUES(31,$1,$2),(32,$1,$2)`, recovery.InputID, recovery.Subfolder+"/"+recovery.Filename)
	if ok, err := New(db).BeginFluxAutoVerificationSubmission(ctx, 1, recoveryJob, recovery.ModelID); err != nil || ok {
		t.Fatal("existing batch submission grant", ok, err)
	}
	if ok, err := New(db).BeginFluxAutoVerificationSubmission(ctx, 1, recoveryJob, recovery.ModelID); err != nil || ok {
		t.Fatal("existing batch unknown replay", ok, err)
	}
	if err := New(db).BindLoraAutoInputBatch(ctx, 1, recoveryJob, recovery.ModelID); err != nil {
		t.Fatal("existing batch reconcile", err)
	}
	if err := New(db).BindLoraAutoInputBatch(ctx, 1, recoveryJob, recovery.ModelID); err != nil {
		t.Fatal("existing batch reconcile replay", err)
	}
}
