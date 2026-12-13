package gateway

import (
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

func TestTrainingStepFromLog(t *testing.T) {
	for _, tc := range []struct {
		name           string
		lines          []string
		expected, step int
		ok             bool
	}{
		{"valid", []string{"steps:  25%|##        | 400/1600 [05:00<15:00, 1.33it/s]"}, 1600, 400, true},
		{"zero", []string{"steps:   0%|          | 0/1600 [00:00<?, ?it/s]"}, 1600, 0, true},
		{"latest", []string{"steps:  25%|##| 400/1600 [00:01<00:02]", "steps:  26%|##| 416/1600 [00:01<00:02]"}, 1600, 416, true},
		{"unrelated", []string{"cache: 100%|###| 1600/1600 [00:01<00:00]", "Loaded 1/1 components"}, 1600, 0, false},
		{"wrong total", []string{"steps: 100%|###| 100/100 [00:01<00:00]"}, 1600, 0, false},
		{"out of bounds", []string{"steps: 100%|###| 1601/1600 [00:01<00:00]"}, 1600, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			point := trainingTelemetryFromLog(tc.lines, tc.expected)
			step, ok := 0, point != nil
			if ok {
				step = point.Step
			}
			if step != tc.step || ok != tc.ok {
				t.Fatalf("got %d, %v", step, ok)
			}
		})
	}
}

func TestLoraTrainingTelemetryComparisonAndCompatibility(t *testing.T) {
	job := domain.LoraTrainingJob{PublicID: "gateway", AgentJobID: "agent", ProfileID: "profile", MaxTrainSteps: 100, State: domain.LoraTrainingRunning}
	status := loratraining.JobStatus{ID: "agent", GatewayJobID: "gateway", ProfileID: "profile", State: "running",
		LogTail: []string{"steps: 100%|##| 100/100 [00:10<00:00, 3.20s/it, avr_loss=0.42]"}}
	legacy := loraTrainingJSON(job, &status, false)
	if legacy.TrainingStep == nil || *legacy.TrainingStep != 100 || legacy.TrainingTelemetry == nil || legacy.TrainingComparison != nil {
		t.Fatalf("legacy progress was lost: %+v", legacy)
	}
	status.TrainingTelemetry = &loratraining.TrainingTelemetry{Step: 100, TotalSteps: 100}
	status.ComparisonFrameTotal, status.ComparisonActiveStep = 4, 52
	status.ComparisonFrames = []loratraining.CheckpointFrame{{Case: 1, Step: 26}}
	comparing := loraTrainingJSON(job, &status, false)
	p := comparing.TrainingComparison
	if comparing.TrainingStep != nil || comparing.TrainingTelemetry == nil || p == nil || !p.Live || p.Step != 52 || p.Completed != 1 ||
		p.Preview != "/api/lora-training/checkpoint-versions/gateway/frames/1/26" || len(p.Frames) != 1 ||
		p.Frames[0] != (loraTrainingFramePreview{Case: 1, Step: 26, URL: p.Preview}) {
		t.Fatalf("invalid comparison progress: %+v, %+v", comparing, p)
	}
	job.State, job.Progress = domain.LoraTrainingCompleted, 100
	done := loraTrainingJSON(job, &status, false)
	if done.State != "completed" || done.CanCancel || done.TrainingComparison == nil || done.TrainingComparison.Live || done.TrainingTelemetry == nil {
		t.Fatalf("stale agent state overwrote completed job: %+v", done)
	}
	status.ExecutionUnconfirmed = true
	unconfirmed := loraTrainingJSON(job, &status, false)
	if unconfirmed.TrainingTelemetry != nil || unconfirmed.TrainingComparison != nil {
		t.Fatalf("published unconfirmed telemetry: %+v", unconfirmed)
	}
}

func TestTrainingRunVerificationDoesNotReuseTrainingCounter(t *testing.T) {
	job := domain.LoraTrainingJob{PublicID: "gateway", AgentJobID: "agent", MaxTrainSteps: 100, State: domain.LoraTrainingRunning, LearningRate: 0.0001, Seed: 4611686018427387904}
	status := loratraining.JobStatus{ID: "agent", GatewayJobID: "gateway", State: "running",
		TrainingTelemetry: &loratraining.TrainingTelemetry{Step: 100, TotalSteps: 100},
		RunProgress:       &loratraining.TrainingRunProgress{Phases: []loratraining.TrainingRunPhase{{Key: "train", Outcome: "completed"}, {Key: "verify"}}}}
	got := loraTrainingJSON(job, &status, false)
	if got.TrainingRun == nil || got.TrainingStep != nil || got.TrainingTelemetry == nil || got.LearningRate != 0.0001 || got.TrainingSeed != "4611686018427387904" {
		t.Fatalf("incorrect verification progress: %+v", got)
	}
}
