package loratraining

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const TrainingLossHistoryLimit = 96

type TrainingLossPoint struct {
	Step int     `json:"step"`
	Loss float64 `json:"loss"`
}

type TrainingTelemetry struct {
	Step           int                 `json:"step"`
	TotalSteps     int                 `json:"total_steps"`
	ObservedAt     time.Time           `json:"observed_at,omitzero"`
	SecondsPerStep *float64            `json:"seconds_per_step,omitempty"`
	AverageLoss    *float64            `json:"average_loss,omitempty"`
	LossHistory    []TrainingLossPoint `json:"loss_history,omitempty"`
}

func (t *TrainingTelemetry) Clone() *TrainingTelemetry {
	if t == nil {
		return nil
	}
	copy := *t
	if t.SecondsPerStep != nil {
		value := *t.SecondsPerStep
		copy.SecondsPerStep = &value
	}
	if t.AverageLoss != nil {
		value := *t.AverageLoss
		copy.AverageLoss = &value
	}
	copy.LossHistory = slices.Clone(t.LossHistory)
	return &copy
}

var (
	stepLine = regexp.MustCompile(`(?i)^steps:\s*\d{1,3}%\s*\|[^|]*\|\s*(\d+)\s*/\s*(\d+)\s*\[`)
	stepRate = regexp.MustCompile(`,\s*([0-9]+(?:\.[0-9]+)?)\s*(s/it|it/s)(?:\s*,|$)`)
	stepLoss = regexp.MustCompile(`,\s*avr_loss=([0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?)(?:\s*,|$)`)
)

// ParseTrainingTelemetry reads only optimizer steps, never cache or render counters.
func ParseTrainingTelemetry(line string, expected int) (TrainingTelemetry, bool) {
	line = strings.TrimSpace(line)
	match := stepLine.FindStringSubmatchIndex(line)
	if match == nil || expected < 1 {
		return TrainingTelemetry{}, false
	}
	step, errStep := strconv.Atoi(line[match[2]:match[3]])
	total, errTotal := strconv.Atoi(line[match[4]:match[5]])
	if errStep != nil || errTotal != nil || total != expected || step > total {
		return TrainingTelemetry{}, false
	}
	point := TrainingTelemetry{Step: step, TotalSteps: total}
	if fields, _, ok := strings.Cut(line[match[1]:], "]"); ok {
		if m := stepRate.FindStringSubmatch(fields); m != nil {
			if value, err := strconv.ParseFloat(m[1], 64); err == nil && value > 0 {
				if m[2] == "it/s" {
					value = 1 / value
				}
				if value > 0 && !math.IsInf(value, 0) {
					point.SecondsPerStep = &value
				}
			}
		}
		if m := stepLoss.FindStringSubmatch(fields); m != nil {
			if value, err := strconv.ParseFloat(m[1], 64); err == nil && !math.IsInf(value, 0) {
				point.AverageLoss = &value
			}
		}
	}
	return point, true
}
