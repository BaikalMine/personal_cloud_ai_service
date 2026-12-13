package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func TestAutoVerificationPersistenceIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_AUTO_VERIFICATION_DATABASE_URL")
	if dsn == "" {
		t.Skip("dedicated TEST_AUTO_VERIFICATION_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := database.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprintf("%x", time.Now().UnixNano())
	var user, other int64
	for _, id := range []*int64{&user, &other} {
		if err := db.QueryRowContext(ctx, `INSERT INTO users(username,password_hash,role) VALUES($1,'disabled','user') RETURNING id`, fmt.Sprintf("autocheck-%s-%t", suffix, id == &other)).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		_, _ = db.Exec(`DELETE FROM lora_training_jobs WHERE user_id IN ($1,$2)`, user, other)
		_, _ = db.Exec(`DELETE FROM users WHERE id IN ($1,$2)`, user, other)
	}()
	repo := store.New(db)
	jobID := "autocheck-job-" + suffix
	job, err := repo.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: jobID, RequestID: jobID, UserID: user, ProfileID: "profile", Family: "krea2", BaseModel: "fixture", Name: "Fixture training", OutputName: "fixture", TriggerWord: "fixture", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 1, DatasetPath: "fixture", AutoVerification: &domain.LoraAutoVerificationPlan{ImageLimit: 21, PlanCipher: []byte("encrypted-fixture"), PlanSHA256: strings.Repeat("a", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.CreateAutoVerification(ctx, user, jobID, "fixture:model", strings.Repeat("a", 64)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unfinished training: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_training_jobs SET state='completed' WHERE id=$1`, job.ID); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 64)
	snapshot, err := repo.AutoVerificationPlanSnapshot(ctx, user, jobID)
	if err != nil || snapshot.ImageLimit != 21 || string(snapshot.PlanCipher) != "encrypted-fixture" {
		t.Fatalf("plan snapshot: %+v %v", snapshot, err)
	}
	if _, err := repo.AutoVerificationPlanSnapshot(ctx, other, jobID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign snapshot: %v", err)
	}
	if created, err := repo.FreezeAutoVerificationCatalogWithEligible(ctx, user, jobID, []byte("encrypted-catalog"), digest, 8, 8); err != nil || !created {
		t.Fatalf("freeze catalog: %v", err)
	}
	if created, err := repo.FreezeAutoVerificationCatalogWithEligible(ctx, user, jobID, []byte("another-ciphertext"), digest, 8, 8); err != nil || created {
		t.Fatalf("catalog replay: %v", err)
	}
	if _, err := repo.FreezeAutoVerificationCatalogWithEligible(ctx, user, jobID, []byte("encrypted-catalog"), strings.Repeat("b", 64), 8, 8); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("catalog conflict: %v", err)
	}
	for i := 0; i < 8; i++ {
		p := store.AutoVerificationModelPlan{ModelID: fmt.Sprintf("model-%d", i), PlanSHA256: digest, PlanCipher: []byte("encrypted-model"), RequestID: fmt.Sprintf("request-%s-%d", suffix, i), BatchID: fmt.Sprintf("batch-id-%s-%d", suffix, i), State: "prepared", ImageCount: 3}
		got, created, err := repo.PrepareAutoVerificationModel(ctx, user, jobID, p)
		if err != nil || !created {
			t.Fatalf("prepare %d: %+v %v", i, got, err)
		}
		if i == 7 && got.State != "budget_exhausted" {
			t.Fatalf("missing budget state: %+v", got)
		}
		if i < 7 && got.State != "prepared" {
			t.Fatalf("unexpected budget state: %+v", got)
		}
		again, created, err := repo.PrepareAutoVerificationModel(ctx, user, jobID, p)
		if err != nil || created || again.RequestID != p.RequestID || again.BatchID != p.BatchID {
			t.Fatalf("replay: %+v %v", again, err)
		}
	}
	models, err := repo.ListAutoVerificationModelPlans(ctx, user, jobID)
	if err != nil || len(models) != 8 {
		t.Fatalf("models: %d %v", len(models), err)
	}
	starts := make(chan bool, 4)
	startErrors := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() {
			begun, err := repo.BeginAutoVerificationSubmission(ctx, user, jobID, "model-0")
			starts <- begun
			startErrors <- err
		}()
	}
	startCount := 0
	for i := 0; i < 4; i++ {
		if <-starts {
			startCount++
		}
		if err := <-startErrors; err != nil {
			t.Fatal(err)
		}
	}
	if startCount != 1 {
		t.Fatalf("concurrent begins: %d", startCount)
	}
	if begun, err := repo.BeginAutoVerificationSubmission(ctx, user, jobID, "model-0"); err != nil || begun {
		t.Fatalf("repeat begin: %v", err)
	}
	if begun, err := repo.BeginAutoVerificationSubmission(ctx, user, jobID, "model-7"); err != nil || begun {
		t.Fatalf("budget begin: %v", err)
	}
	if resolved, err := repo.ReconcileAutoVerificationSubmission(ctx, user, jobID, "model-0"); err != nil || resolved {
		t.Fatalf("unconfirmed batch: %v", err)
	}
	if p, err := store.New(db).AutoVerificationModelPlan(ctx, user, jobID, "model-0"); err != nil || p.State != "unknown" {
		t.Fatalf("uncertain recovery: %+v %v", p, err)
	}
	const model = "fixture:model"
	var wg sync.WaitGroup
	created := make(chan bool, 8)
	failures := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, wasCreated, err := repo.CreateAutoVerification(ctx, user, jobID, model, digest)
			if err != nil {
				failures <- err
			} else {
				created <- wasCreated
			}
		}()
	}
	wg.Wait()
	close(created)
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	count := 0
	for value := range created {
		if value {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("created %d records", count)
	}
	if _, _, err := repo.CreateAutoVerification(ctx, user, jobID, model, strings.Repeat("b", 64)); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("configuration conflict: %v", err)
	}
	if _, err := repo.AutoVerification(ctx, other, jobID, model); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign read: %v", err)
	}
	if _, _, err := repo.CreateAutoVerification(ctx, other, jobID, model, digest); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign create: %v", err)
	}
	if _, created, err := repo.CreateAutoVerification(ctx, user, jobID, "fixture:other", digest); err != nil || !created {
		t.Fatalf("second model: %v", err)
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			_, _, err := repo.UpdateAutoVerification(ctx, user, jobID, "fixture:other", store.AutoVerificationUpdate{OperationID: fmt.Sprintf("competing-op-%04d", i), State: "running", Progress: 10})
			results <- err
		}(i)
	}
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, store.ErrAutoVerificationConflict)) || (second == nil && errors.Is(first, store.ErrAutoVerificationConflict))) {
		t.Fatalf("concurrent updates: %v, %v", first, second)
	}
	update := store.AutoVerificationUpdate{OperationID: "operation-0000001", State: "running", Progress: 25, ResultCipher: []byte("ciphertext")}
	v, applied, err := repo.UpdateAutoVerification(ctx, user, jobID, model, update)
	if err != nil || !applied || v.Revision != 1 {
		t.Fatalf("start: %+v %v %v", v, applied, err)
	}
	v, applied, err = repo.UpdateAutoVerification(ctx, user, jobID, model, update)
	if err != nil || applied || v.Revision != 1 {
		t.Fatalf("replay: %+v %v %v", v, applied, err)
	}
	changed := update
	changed.Progress = 26
	if _, _, err := repo.UpdateAutoVerification(ctx, user, jobID, model, changed); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("operation reuse: %v", err)
	}
	changed.OperationID = "operation-0000002"
	if _, _, err := repo.UpdateAutoVerification(ctx, user, jobID, model, changed); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	changed.ExpectedRevision, changed.State, changed.Progress = 1, "completed", 100
	if _, applied, err := repo.UpdateAutoVerification(ctx, user, jobID, model, changed); err != nil || !applied {
		t.Fatalf("completion: %v", err)
	}
	if v, err := store.New(db).AutoVerification(ctx, user, jobID, model); err != nil || v.State != "completed" || v.Revision != 2 {
		t.Fatalf("read after restart: %+v %v", v, err)
	}
	changed.OperationID, changed.ExpectedRevision = "operation-0000003", 2
	if _, _, err := repo.UpdateAutoVerification(ctx, user, jobID, model, changed); !errors.Is(err, store.ErrAutoVerificationConflict) {
		t.Fatalf("terminal update: %v", err)
	}
	fluxID := "autocheck-flux-" + suffix
	flux, err := repo.CreateLoraTrainingJob(ctx, domain.CreateLoraTrainingJobParams{PublicID: fluxID, RequestID: fluxID, UserID: user, ProfileID: "profile", Family: "flux2-klein", BaseModel: "fixture", Name: "Flux fixture", OutputName: "fixture", TriggerWord: "fixture", ConceptType: "object", Preset: "quick", Resolution: 512, MaxTrainSteps: 100, NetworkDim: 16, NetworkAlpha: 16, LearningRate: 0.001, Seed: 1, SampleCount: 5, DatasetBytes: 1, DatasetPath: "fixture", AutoVerification: &domain.LoraAutoVerificationPlan{ImageLimit: 60, PlanCipher: []byte("encrypted-fixture"), PlanSHA256: digest}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE lora_training_jobs SET state='completed' WHERE id=$1`, flux.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FreezeAutoVerificationCatalogWithEligible(ctx, user, fluxID, []byte("encrypted-catalog"), digest, 1, 1); err != nil {
		t.Fatal(err)
	}
	fluxPlan := store.AutoVerificationModelPlan{ModelID: "flux:model", PlanSHA256: digest, PlanCipher: []byte("encrypted-model"), RequestID: "flux-request-00001", BatchID: "flux-batch-000001", State: "prepared", ImageCount: 3}
	if _, _, err := repo.PrepareAutoVerificationModel(ctx, user, fluxID, fluxPlan); !errors.Is(err, store.ErrAutoVerificationInvalid) {
		t.Fatalf("unverified Flux reference: %v", err)
	}
	fluxPlan.State, fluxPlan.Reason, fluxPlan.ImageCount = "skipped", "reference_unavailable", 0
	if p, created, err := repo.PrepareAutoVerificationModel(ctx, user, fluxID, fluxPlan); err != nil || !created || p.State != "skipped" {
		t.Fatalf("Flux skip: %+v %v", p, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM lora_training_jobs WHERE id=$1`, job.ID); err == nil {
		t.Fatal("deletion without a fence succeeded")
	}
	if err := repo.BeginLoraDeletion(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM lora_training_jobs WHERE id=$1`, job.ID); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM lora_auto_verifications WHERE training_job_id=$1`, job.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("cascade: %d %v", remaining, err)
	}
}
