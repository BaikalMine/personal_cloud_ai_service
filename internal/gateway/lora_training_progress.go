package gateway

import (
	"fmt"
	"net/url"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

type loraTrainingComparisonProgress struct {
	Completed int                        `json:"completed"`
	Total     int                        `json:"total"`
	Live      bool                       `json:"live"`
	Step      int                        `json:"active_step,omitempty"`
	LastStep  int                        `json:"last_step,omitempty"`
	Preview   string                     `json:"preview_url,omitempty"`
	Frames    []loraTrainingFramePreview `json:"frames,omitempty"`
}

type loraTrainingFramePreview struct {
	Case int    `json:"case"`
	Step int    `json:"step"`
	URL  string `json:"url"`
}

func trainingTelemetryFromLog(lines []string, expected int) *loratraining.TrainingTelemetry {
	for i := len(lines) - 1; i >= 0; i-- {
		if point, ok := loratraining.ParseTrainingTelemetry(lines[i], expected); ok {
			return &point
		}
	}
	return nil
}

func addLoraTrainingTelemetry(result *loraTrainingJobJSON, job domain.LoraTrainingJob, status loratraining.JobStatus) {
	if status.ID != job.AgentJobID || status.GatewayJobID != job.PublicID ||
		status.ProfileID != "" && status.ProfileID != job.ProfileID ||
		status.ExecutionUnconfirmed || !loraTrainingStateFromAgent(status.State).Valid() {
		return
	}
	point := status.TrainingTelemetry
	if point != nil && (point.TotalSteps != job.MaxTrainSteps || point.TotalSteps < 1 || point.Step < 0 || point.Step > point.TotalSteps ||
		len(point.LossHistory) > loratraining.TrainingLossHistoryLimit) {
		point = nil
	}
	live := !job.State.Terminal() && status.State == "running"
	exactTrainingPhase := true
	if run := status.RunProgress; run != nil && len(run.Phases) > 0 && len(run.Phases) <= 8 {
		result.TrainingRun = run
		last := run.Phases[len(run.Phases)-1]
		exactTrainingPhase = last.Key == "train" && last.Outcome == ""
	}
	count, total := len(status.ComparisonFrames), status.ComparisonFrameTotal
	if total > 0 && total <= 16 && count <= total {
		comparison := &loraTrainingComparisonProgress{Completed: count, Total: total, Live: live}
		if live && count < total && status.ComparisonActiveStep > 0 && status.ComparisonActiveStep <= job.MaxTrainSteps {
			comparison.Step = status.ComparisonActiveStep
		}
		seen := make(map[[2]int]bool)
		for _, frame := range status.ComparisonFrames {
			key := [2]int{frame.Case, frame.Step}
			if frame.Case >= 1 && frame.Case <= 4 && frame.Step >= 1 && frame.Step <= min(job.MaxTrainSteps, 5000) {
				if seen[key] {
					continue
				}
				seen[key] = true
				comparison.LastStep = frame.Step
				comparison.Preview = fmt.Sprintf("/api/lora-training/checkpoint-versions/%s/frames/%d/%d", url.PathEscape(job.PublicID), frame.Case, frame.Step)
				comparison.Frames = append(comparison.Frames, loraTrainingFramePreview{Case: frame.Case, Step: frame.Step, URL: comparison.Preview})
			}
		}
		result.TrainingComparison = comparison
	}
	if point == nil && live && total == 0 && exactTrainingPhase {
		point = trainingTelemetryFromLog(status.LogTail, job.MaxTrainSteps)
	}
	result.TrainingTelemetry = point
	if point != nil && live && total == 0 && exactTrainingPhase {
		result.TrainingStep, result.TrainingTotalSteps = &point.Step, &point.TotalSteps
	}
}
