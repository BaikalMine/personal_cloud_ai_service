package gateway

import (
	"testing"

	"ai-access-gateway/internal/promptassistant"
)

func TestAutoVisionAggregateRequiresEveryResult(t *testing.T) {
	plan := autoVisionPlan{Items: []autoVisionPlanItem{{Position: 2, GenerationJobID: "job-one", MediaID: 1}, {Position: 3, GenerationJobID: "job-two", MediaID: 2}}}
	one := autoVisionCollectedItem{Position: 2, GenerationJobID: "job-one", MediaID: 1, Assessment: promptassistant.LoraVerificationAssessment{Status: "needs_review"}}
	two := autoVisionCollectedItem{Position: 3, GenerationJobID: "job-two", MediaID: 2, Assessment: promptassistant.LoraVerificationAssessment{Status: "needs_review"}}
	result, err := buildAutoVisionAggregate(plan, []autoVisionCollectedItem{two, one})
	if err != nil || result.Status != "needs_review" || len(result.Items) != 2 || result.Items[0].Position != 2 {
		t.Fatal("complete aggregate rejected", err)
	}
	for _, invalid := range [][]autoVisionCollectedItem{{one}, {one, one}, {one, {Position: 3, GenerationJobID: "other", MediaID: 2, Assessment: two.Assessment}}, {one, {Position: 3, GenerationJobID: "job-two", MediaID: 2, Assessment: promptassistant.LoraVerificationAssessment{Status: "approved"}}}} {
		if _, err := buildAutoVisionAggregate(plan, invalid); err == nil {
			t.Fatal("incomplete or mismatched aggregate accepted")
		}
	}
}
