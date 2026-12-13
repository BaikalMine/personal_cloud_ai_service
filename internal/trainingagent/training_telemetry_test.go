package trainingagent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ai-access-gateway/internal/loratraining"
)

func TestTrainingTelemetryPersistsIndependentlyOfLogTail(t *testing.T) {
	record := &jobRecord{Spec: loratraining.JobSpec{MaxSteps: 100}, Status: loratraining.JobStatus{ID: "job"}}
	c := &Controller{config: Config{RootDir: t.TempDir()}, jobs: map[string]*jobRecord{"job": record}}
	if err := os.MkdirAll(c.jobDir("job"), 0o750); err != nil {
		t.Fatal(err)
	}
	c.commandLine("job", "running", "training", 40, 94, "steps: 20%|#| 20/100 [00:10<00:40, 2.00it/s, avr_loss=0.5]")
	for range 90 {
		c.commandLine("job", "running", "training", 40, 94, "other trainer output")
	}
	c.commandLine("job", "running", "training", 40, 94, "steps: 19%|#| 19/100 [00:10<00:40, 2.00it/s, avr_loss=0.6]")
	c.setProgress("job", "installing", "installing", 96, "")
	data, err := os.ReadFile(filepath.Join(c.jobDir("job"), "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved jobRecord
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	point := saved.Status.TrainingTelemetry
	if point == nil || point.Step != 20 || point.SecondsPerStep == nil || *point.SecondsPerStep != 0.5 || point.ObservedAt.IsZero() {
		t.Fatalf("unexpected persisted training point: %+v", point)
	}
	if saved.Status.Stage != "installing" || len(point.LossHistory) != 1 || point.LossHistory[0].Loss != 0.5 {
		t.Fatalf("job or history changed: %+v", saved.Status)
	}
	cloned := cloneStatus(record.Status)
	cloned.TrainingTelemetry.LossHistory[0].Loss = 1
	*cloned.TrainingTelemetry.AverageLoss = 1
	if record.Status.TrainingTelemetry.LossHistory[0].Loss != 0.5 || *record.Status.TrainingTelemetry.AverageLoss != 0.5 {
		t.Fatal("status clone aliases live metrics")
	}
}

func TestTrainingTelemetryRetainsBoundedLossHistory(t *testing.T) {
	var record jobRecord
	now := time.Now()
	const total = 5000
	for step := 0; step <= total; step++ {
		loss := 1 / float64(step+1)
		updateTrainingTelemetry(&record, loratraining.TrainingTelemetry{Step: step, TotalSteps: total, AverageLoss: &loss}, now.Add(time.Duration(step)*time.Second))
	}
	history := record.Status.TrainingTelemetry.LossHistory
	if len(history) < 2 || len(history) > loratraining.TrainingLossHistoryLimit || history[0].Step != 0 || history[len(history)-1].Step != total {
		t.Fatalf("unexpected loss history: %+v", history)
	}
}
