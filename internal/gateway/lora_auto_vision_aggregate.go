package gateway

import "ai-access-gateway/internal/promptassistant"

type autoVisionCollectedItem struct {
	Position        int                                        `json:"position"`
	GenerationJobID string                                     `json:"generation_job_id"`
	MediaID         int64                                      `json:"media_id"`
	Assessment      promptassistant.LoraVerificationAssessment `json:"assessment"`
}

type autoVisionAggregate struct {
	Version int                       `json:"version"`
	Status  string                    `json:"status"`
	Items   []autoVisionCollectedItem `json:"items"`
}

// buildAutoVisionAggregate is a pure shape check, not a trust boundary. The
// future finalizer must authenticate each persisted item, recheck ownership and
// source membership, and commit the aggregate atomically before using it.
func buildAutoVisionAggregate(plan autoVisionPlan, results []autoVisionCollectedItem) (autoVisionAggregate, error) {
	var empty autoVisionAggregate
	if len(plan.Items) == 0 || len(results) != len(plan.Items) {
		return empty, errAutoVisionPlanUnavailable
	}
	byPosition := make(map[int]autoVisionCollectedItem, len(results))
	for _, result := range results {
		if _, exists := byPosition[result.Position]; exists || result.Assessment.Status != "needs_review" {
			return empty, errAutoVisionPlanUnavailable
		}
		byPosition[result.Position] = result
	}
	aggregate := autoVisionAggregate{Version: 1, Status: "needs_review", Items: make([]autoVisionCollectedItem, 0, len(plan.Items))}
	for _, item := range plan.Items {
		result, ok := byPosition[item.Position]
		if !ok || result.GenerationJobID != item.GenerationJobID || result.MediaID != item.MediaID {
			return empty, errAutoVisionPlanUnavailable
		}
		aggregate.Items = append(aggregate.Items, result)
	}
	return aggregate, nil
}
