package trainingagent

import (
	"regexp"
	"strconv"
	"time"

	"ai-access-gateway/internal/loratraining"
)

const (
	imagesStage   = "Кешируем изображения"
	captionsStage = "Кешируем описания"
	verifyStage   = "Проверяем итоговый адаптер"
	renderStage   = "Сравниваем версии LoRA"
	reviewStage   = "Оцениваем сходство и промпт"
)

var (
	epochLine = regexp.MustCompile(`^\s*epoch (\d+)/(\d+)\s*$`)
	cacheLine = regexp.MustCompile(`^\s*\d{1,3}%\s*\|[^|]*\|\s*(\d+)\s*/\s*(\d+)\s*\[`)
)

func phaseKey(state, stage string) string {
	switch stage {
	case imagesStage:
		return "images"
	case captionsStage:
		return "captions"
	case verifyStage:
		return "verify"
	case renderStage:
		return "render"
	case reviewStage:
		return "review"
	}
	switch state {
	case "preparing":
		return "prepare"
	case "running":
		return "train"
	case "installing":
		return "publish"
	default:
		return ""
	}
}

func currentPhase(record *jobRecord) *loratraining.TrainingRunPhase {
	run := record.Status.RunProgress
	if run == nil || len(run.Phases) == 0 {
		return nil
	}
	return &run.Phases[len(run.Phases)-1]
}

func enterRunPhase(record *jobRecord, key string, now time.Time) {
	if key == "" {
		return
	}
	last := currentPhase(record)
	if last != nil && last.Key == key {
		if last.Outcome == "" {
			last.ActivityAt = now
		}
		return
	}
	closeRunPhase(record, "completed", now)
	if record.Status.RunProgress == nil {
		record.Status.RunProgress = &loratraining.TrainingRunProgress{ComparisonPlanned: record.Spec.CheckpointComparison != nil}
	}
	run := record.Status.RunProgress
	if len(run.Phases) >= 8 {
		return
	}
	run.Phases = append(run.Phases, loratraining.TrainingRunPhase{Key: key, StartedAt: now, ActivityAt: now})
}

func closeRunPhase(record *jobRecord, outcome string, now time.Time) {
	if phase := currentPhase(record); phase != nil && phase.Outcome == "" {
		phase.Outcome, phase.FinishedAt = outcome, now
	}
}

func observeRunOutput(record *jobRecord, key, line string, now time.Time) {
	phase := currentPhase(record)
	if phase == nil || phase.Key != key || phase.Outcome != "" {
		return
	}
	phase.ActivityAt = now
	switch key {
	case "train":
		if point := record.Status.TrainingTelemetry; point != nil {
			phase.Done, phase.Total = point.Step, point.TotalSteps
		}
		if matches := epochLine.FindStringSubmatch(line); matches != nil {
			epoch, err := strconv.Atoi(matches[1])
			total, totalErr := strconv.Atoi(matches[2])
			run := record.Status.RunProgress
			if err == nil && totalErr == nil && epoch >= 1 && epoch <= total && total <= record.Spec.MaxSteps && epoch >= run.Epoch {
				run.Epoch, run.Epochs = epoch, total
			}
		}
	case "images", "captions":
		// Partial bucket counters are not the size of the whole dataset.
		if matches := cacheLine.FindStringSubmatch(line); matches != nil {
			done, err := strconv.Atoi(matches[1])
			total, totalErr := strconv.Atoi(matches[2])
			if err == nil && totalErr == nil && total > 0 && total == record.Spec.SampleCount && done >= phase.Done && done <= total {
				phase.Done, phase.Total = done, total
			}
		}
	}
}
