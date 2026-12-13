package trainingagent

import (
	"testing"
	"time"

	"ai-access-gateway/internal/loratraining"
)

func TestRunProgressRecordsOnlyVerifiedCountersAndActualEpoch(t *testing.T) {
	record := &jobRecord{Spec: loratraining.JobSpec{SampleCount: 60, MaxSteps: 1200}}
	start := time.Now().UTC()
	enterRunPhase(record, "prepare", start)
	enterRunPhase(record, "prepare", start.Add(time.Second))
	enterRunPhase(record, "images", start.Add(2*time.Second))
	observeRunOutput(record, "images", "50%|###| 15/30 [01:00<01:00]", start.Add(3*time.Second))
	if currentPhase(record).Total != 0 {
		t.Fatal("bucket count was used as the dataset total")
	}
	observeRunOutput(record, "images", " 50%|###| 30/60 [01:00<01:00]", start.Add(4*time.Second))
	enterRunPhase(record, "captions", start.Add(5*time.Second))
	enterRunPhase(record, "train", start.Add(6*time.Second))
	observeRunOutput(record, "train", "epoch 2/20", start.Add(7*time.Second))
	observeRunOutput(record, "train", "epoch 1/20", start.Add(8*time.Second))
	run := record.Status.RunProgress
	if len(run.Phases) != 4 || run.Phases[0].Outcome != "completed" || run.Phases[0].FinishedAt.Sub(start) != 2*time.Second ||
		run.Phases[1].Done != 30 || run.Phases[1].Total != 60 || run.Epoch != 2 || run.Epochs != 20 {
		t.Fatalf("wrong phase timeline: %+v", run)
	}
	closeRunPhase(record, "cancelled", start.Add(9*time.Second))
	if phase := currentPhase(record); phase.Outcome != "cancelled" || phase.FinishedAt.Sub(phase.StartedAt) != 3*time.Second {
		t.Fatalf("wrong phase terminal outcome: %+v", phase)
	}
	cloned := cloneStatus(record.Status)
	cloned.RunProgress.Phases[0].Outcome = "failed"
	if run.Phases[0].Outcome != "completed" {
		t.Fatal("status clone aliases phase history")
	}
}

func TestFailedComparisonDoesNotTurnSuccessfulWhenPublishing(t *testing.T) {
	record := &jobRecord{}
	now := time.Now().UTC()
	enterRunPhase(record, "render", now)
	closeRunPhase(record, "failed", now.Add(time.Second))
	enterRunPhase(record, "publish", now.Add(2*time.Second))
	closeRunPhase(record, "completed", now.Add(3*time.Second))
	if phases := record.Status.RunProgress.Phases; len(phases) != 2 || phases[0].Outcome != "failed" || phases[1].Outcome != "completed" {
		t.Fatalf("incorrect phase outcomes: %+v", phases)
	}
}
