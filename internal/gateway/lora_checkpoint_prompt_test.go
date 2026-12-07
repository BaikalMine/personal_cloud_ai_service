package gateway

import (
	"testing"

	"ai-access-gateway/internal/domain"
)

func TestTrainingCheckpointPlanPreservesLegacyAndSceneMatrix(t *testing.T) {
	settings := domain.LoraDatasetSettings{CheckpointCases: []domain.LoraVerificationCase{
		{Prompt: "A portrait by a brick wall", Seed: "42"}, {Prompt: "A portrait by a brick wall", Seed: "43"},
	}}
	plan, err := trainingCheckpointPlan(settings, "token_person")
	if err != nil || len(plan.Cases) != 2 || plan.Cases[0].Prompt != "token_person, A portrait by a brick wall" ||
		plan.Cases[0].Prompt != plan.Cases[1].Prompt || plan.Cases[0].Seed != "42" || plan.Cases[1].Seed != "43" {
		t.Fatalf("unexpected shared plan: %+v %v", plan, err)
	}
	settings.CheckpointCases = append(settings.CheckpointCases,
		domain.LoraVerificationCase{Prompt: "Different scene", Seed: "42"},
		domain.LoraVerificationCase{Prompt: "Different scene", Seed: "43"})
	plan, err = trainingCheckpointPlan(settings, "token_person")
	if err != nil || len(plan.Cases) != 4 {
		t.Fatalf("scene matrix: %+v %v", plan, err)
	}
	for i, item := range settings.CheckpointCases {
		if plan.Cases[i].Prompt != "token_person, "+item.Prompt || plan.Cases[i].Seed != item.Seed {
			t.Fatalf("changed scene/seed order at %d", i)
		}
	}
	settings.CheckpointCases[3] = settings.CheckpointCases[2]
	if _, err := trainingCheckpointPlan(settings, "token_person"); err == nil {
		t.Fatal("accepted duplicate pair")
	}
}
