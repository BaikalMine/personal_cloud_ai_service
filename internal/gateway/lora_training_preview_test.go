package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

type previewFrameFixture struct {
	status loratraining.JobStatus
	cases  []int
}

func (f *previewFrameFixture) Status(context.Context, string) (loratraining.JobStatus, error) {
	return f.status, nil
}

func (f *previewFrameFixture) ComparisonFrame(_ context.Context, _ string, caseIndex, step int) ([]byte, error) {
	f.cases = append(f.cases, caseIndex)
	if step == 100 && caseIndex == 2 {
		return []byte("fixture"), nil
	}
	return nil, errors.New("file unavailable")
}

func TestFinalTrainingFrameSelectsSurvivingFinalOnly(t *testing.T) {
	job := domain.LoraTrainingJob{PublicID: "training", AgentJobID: "agent", ProfileID: "profile", MaxTrainSteps: 100}
	f := &previewFrameFixture{status: loratraining.JobStatus{ID: "agent", GatewayJobID: "training", ProfileID: "profile", State: "completed",
		ComparisonFrames: []loratraining.CheckpointFrame{{Case: 3, Step: 50}, {Case: 0, Step: 100}, {Case: 1, Step: 100}, {Case: 1, Step: 100}, {Case: 2, Step: 100}}}}
	if string(finalTrainingFrame(context.Background(), f, job)) != "fixture" || len(f.cases) != 2 || f.cases[0] != 1 || f.cases[1] != 2 {
		t.Fatalf("unexpected final frame selection: %v", f.cases)
	}
	f.status.GatewayJobID = "other"
	if data := finalTrainingFrame(context.Background(), f, job); data != nil || len(f.cases) != 2 {
		t.Fatal("mismatched agent inventory used")
	}
}

func TestTrainingVerificationPreviewUIContract(t *testing.T) {
	expiry := time.Now().Add(time.Hour)
	v := makeTaskView(domain.Task{Kind: "lora_training", ID: "run", Preview: &domain.TaskPreview{MediaType: "verification", MediaID: 12, ExpiresAt: expiry}})
	if v.Preview == nil || v.Preview.SourceType != "verification" || v.Preview.ExpiresUnix != expiry.UnixMilli() ||
		v.Preview.Sensitive || v.Preview.URL != "/api/tasks/thumbnail?id=run&kind=lora_training&ref=media%3A12&sensitive=0" ||
		v.Preview.Label != "Кадр проверки обученной LoRA" {
		t.Fatalf("unexpected UI preview: %+v", v.Preview)
	}
}
