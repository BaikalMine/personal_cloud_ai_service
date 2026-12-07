package trainingagent

import (
	"time"

	"ai-access-gateway/internal/loratraining"
)

// The live snapshot advances every step; persist on phase changes and at a bounded cadence.
func updateTrainingTelemetry(record *jobRecord, point loratraining.TrainingTelemetry, now time.Time) bool {
	previous := record.Status.TrainingTelemetry
	if previous != nil && point.Step < previous.Step {
		return false
	}
	point.ObservedAt = now
	if previous != nil {
		point.LossHistory = previous.LossHistory
		if point.Step == previous.Step {
			point.ObservedAt = previous.ObservedAt
			if point.SecondsPerStep == nil {
				point.SecondsPerStep = previous.SecondsPerStep
			}
			if point.AverageLoss == nil {
				point.AverageLoss = previous.AverageLoss
			}
		}
	}
	if point.AverageLoss != nil {
		history := point.LossHistory
		stride := max(1, 1+(point.TotalSteps-1)/(loratraining.TrainingLossHistoryLimit-1))
		if len(history) > 0 && history[len(history)-1].Step == point.Step {
			history[len(history)-1].Loss = *point.AverageLoss
		} else if len(history) < loratraining.TrainingLossHistoryLimit &&
			(len(history) == 0 || point.Step == point.TotalSteps || point.Step-history[len(history)-1].Step >= stride) {
			point.LossHistory = append(history, loratraining.TrainingLossPoint{Step: point.Step, Loss: *point.AverageLoss})
		}
	}
	record.Status.TrainingTelemetry = &point
	if previous == nil || point.Step == point.TotalSteps && previous.Step != point.Step ||
		now.Sub(record.telemetryPersistedAt) >= 15*time.Second {
		record.telemetryPersistedAt = now
		return true
	}
	return false
}
