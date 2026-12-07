package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func TestAutoResultRequiresOwnerAndExactBinding(t *testing.T) {
	owner, trainingID, generationID := int64(1), int64(10), int64(30)
	artifact := domain.LoraFileIdentity{Name: "fixture.safetensors", Bytes: 1, SHA256: "fixture"}
	job := domain.LoraTrainingJob{ID: trainingID, PublicID: "training-fixture-01", UserID: &owner, State: domain.LoraTrainingCompleted, Provenance: &domain.LoraTrainingProvenance{ProfileSHA256: "profile", Artifact: &artifact}}
	plan := store.AutoVerificationModelPlan{State: "submitted", ModelID: "model", PlanSHA256: "digest", BatchID: "batch-fixture-0001", RequestID: "request-fixture-01", ImageCount: 3}
	batch := domain.GenerationBatch{ID: 20, PublicID: plan.BatchID, UserID: &owner, RequestID: plan.RequestID, Mode: domain.GenerationBatchLoraVerification, TotalCount: 3}
	verification := domain.LoraVerification{BatchID: batch.ID, BatchPublicID: batch.PublicID, TrainingJobID: &trainingID, TrainingPublicID: job.PublicID, ModelID: plan.ModelID, RequestSHA256: plan.PlanSHA256, ProfileSHA256: "profile", Artifact: artifact}
	if !autoResultHasBinding(job, plan, verification, batch) {
		t.Fatal("valid binding rejected")
	}
	verification.Members = []domain.LoraVerificationMember{{LoraVerificationMemberSpec: domain.LoraVerificationMemberSpec{VariantIndex: 0}, JobID: &generationID, JobPublicID: "generation-fixture-01", State: "completed"}}
	if autoResultHasCompletedVariant(verification) {
		t.Fatal("baseline treated as LoRA preview")
	}
	verification.Members[0].VariantIndex = 1
	if !autoResultHasCompletedVariant(verification) {
		t.Fatal("completed candidate missed")
	}
	views := []generationJobView{{JobID: "generation-fixture-01", JobState: "completed", Media: []generationMediaView{{MediaType: "image", URL: "/private", ExpiresUnix: 101}}}}
	if !autoResultHasLivePreview(verification, views, 100) || autoResultHasLivePreview(verification, views, 101) {
		t.Fatal("preview expiration not enforced")
	}
	views[0].JobID = "another-generation"
	if autoResultHasLivePreview(verification, views, 100) {
		t.Fatal("unrelated preview accepted")
	}
	verification.Members[0].JobID = nil
	if autoResultHasCompletedVariant(verification) {
		t.Fatal("deleted job treated as result")
	}
	other := int64(2)
	batch.UserID = &other
	if autoResultHasBinding(job, plan, verification, batch) {
		t.Fatal("foreign batch accepted")
	}
	batch.UserID = &owner
	verification.ModelID = "other"
	if autoResultHasBinding(job, plan, verification, batch) {
		t.Fatal("foreign model accepted")
	}
	verification.ModelID = plan.ModelID
	verification.RequestSHA256 = "other"
	if autoResultHasBinding(job, plan, verification, batch) {
		t.Fatal("changed request accepted")
	}
}

func TestAutoResultsRejectWritesAndUnauthenticatedReads(t *testing.T) {
	app := &App{}
	for _, tc := range []struct {
		method string
		status int
	}{{http.MethodPost, http.StatusMethodNotAllowed}, {http.MethodGet, http.StatusUnauthorized}} {
		w := httptest.NewRecorder()
		app.handleLoraAutoResults(w, httptest.NewRequest(tc.method, "/api/lora-training/auto-results/training-fixture-01", nil))
		if w.Code != tc.status {
			t.Fatalf("%s: %d", tc.method, w.Code)
		}
	}
}

func TestAutoResultCoverageDoesNotConflateGenerationAndAssessment(t *testing.T) {
	for _, tc := range []struct {
		name string
		models []autoResultView
		status string
		generated, pending, skipped, budget, failed, cancelled, unavailable int
	}{
		{"empty", nil, "empty", 0, 0, 0, 0, 0, 0, 0},
		{"generation only", []autoResultView{{State: "available"}}, "all_generated", 1, 0, 0, 0, 0, 0, 0},
		{"pending", []autoResultView{{State: "available"}, {State: "pending"}}, "in_progress", 1, 1, 0, 0, 0, 0, 0},
		{"partial", []autoResultView{{State: "available"}, {State: "skipped"}, {State: "budget_exhausted"}, {State: "failed"}, {State: "cancelled"}, {State: "unavailable"}}, "partial", 1, 0, 1, 1, 1, 1, 1},
		{"none", []autoResultView{{State: "skipped"}, {State: "budget_exhausted"}}, "no_results", 0, 0, 1, 1, 0, 0, 0},
		{"unknown state", []autoResultView{{State: "unexpected"}}, "no_results", 0, 0, 0, 0, 0, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, counts := summarizeAutoResults(tc.models)
			if status != tc.status || counts.Total != len(tc.models) || counts.Generated != tc.generated || counts.Pending != tc.pending || counts.Skipped != tc.skipped || counts.BudgetExhausted != tc.budget || counts.Failed != tc.failed || counts.Cancelled != tc.cancelled || counts.Unavailable != tc.unavailable {
				t.Fatalf("status=%s coverage=%+v", status, counts)
			}
			for _, model := range tc.models { if model.Coverage == "" { t.Fatal("model coverage missing") } }
		})
	}
}

func TestAutoResultBatchRequiresEntireSuccessfulBatch(t *testing.T) {
	for _, tc := range []struct { batch domain.GenerationBatch; want string }{
		{domain.GenerationBatch{TotalCount: 2, CompletedCount: 2}, "completed"},
		{domain.GenerationBatch{TotalCount: 2, CompletedCount: 1, ActiveCount: 1}, "submitted"},
		{domain.GenerationBatch{TotalCount: 2, CompletedCount: 1, FailedCount: 1}, "failed"},
		{domain.GenerationBatch{TotalCount: 2, CompletedCount: 1, CancelledCount: 1}, "cancelled"},
		{domain.GenerationBatch{TotalCount: 2, CompletedCount: 1, MissingCount: 1}, "unavailable"},
		{domain.GenerationBatch{TotalCount: 2, CompletedCount: 1, ExpiredCount: 1}, "unavailable"},
	} {
		if got := autoResultBatchState(tc.batch); got != tc.want { t.Errorf("batch=%+v got=%q want=%q", tc.batch, got, tc.want) }
	}
}
