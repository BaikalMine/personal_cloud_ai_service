package gateway

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func TestAutoBatchWorkerSupportsOnlySingleOutputPlan(t *testing.T) {
	base := domain.LoraVerificationPlan{Version: 1, Cases: []domain.LoraVerificationCase{{Prompt: "fixture", Seed: "42"}}, Weights: []string{"1"}}
	if !isAutoBatchV1Plan(base) {
		t.Fatal("v1 plan rejected")
	}
	legacy := base
	legacy.Weights = []string{"0.5", "1"}
	if isAutoBatchV1Plan(legacy) {
		t.Fatal("legacy multi-weight plan accepted")
	}
	many := base
	many.Cases = append(many.Cases, domain.LoraVerificationCase{Prompt: "second", Seed: "43"})
	if isAutoBatchV1Plan(many) {
		t.Fatal("multiple outputs accepted")
	}
}

func TestAutoBatchWorkerCyclesAndDoesNotStarve(t *testing.T) {
	ctx := context.Background()
	candidates := []store.LoraAutoBatchCandidate{{TrainingID: 10, UserID: 1, TrainingPublicID: "training-0000010"}, {TrainingID: 20, UserID: 2, TrainingPublicID: "training-0000020"}}
	cursor := int64(0)
	plans, dispatches, recoveries := 0, 0, 0
	ops := autoBatchWorkerOps{
		next: func(_ context.Context, after int64) (store.LoraAutoBatchCandidate, error) {
			for _, item := range candidates {
				if item.TrainingID > after {
					return item, nil
				}
			}
			return store.LoraAutoBatchCandidate{}, sql.ErrNoRows
		},
		validate: func(_ context.Context, c store.LoraAutoBatchCandidate) error {
			if c.TrainingID == 10 {
				return errors.New("legacy")
			}
			return nil
		},
		recoverUnknown: func(context.Context, store.LoraAutoBatchCandidate) error { recoveries++; return nil },
		plan:           func(context.Context, store.LoraAutoBatchCandidate) error { plans++; return nil },
		orchestrate:    func(context.Context, store.LoraAutoBatchCandidate) error { dispatches++; return nil },
	}
	if _, err := runAutoBatchWorkerCycle(ctx, &cursor, ops); !errors.Is(err, errAutoBatchWorkerUnsupported) || cursor != 10 || plans != 0 || recoveries != 1 {
		t.Fatal(err, cursor, plans, recoveries)
	}
	if n, err := runAutoBatchWorkerCycle(ctx, &cursor, ops); err != nil || n != 1 || cursor != 20 || plans != 1 || dispatches != 1 {
		t.Fatal(n, err, cursor, plans, dispatches)
	}
	if _, err := runAutoBatchWorkerCycle(ctx, &cursor, ops); !errors.Is(err, errAutoBatchWorkerUnsupported) || cursor != 10 {
		t.Fatal(err, cursor)
	}
}

func TestAutoBatchWorkerNeverOrchestratesAfterPlanningFailure(t *testing.T) {
	ctx := context.Background()
	cursor := int64(0)
	calls := 0
	ops := autoBatchWorkerOps{
		next: func(context.Context, int64) (store.LoraAutoBatchCandidate, error) {
			return store.LoraAutoBatchCandidate{TrainingID: 1}, nil
		},
		validate:    func(context.Context, store.LoraAutoBatchCandidate) error { return nil },
		plan:        func(context.Context, store.LoraAutoBatchCandidate) error { return errors.New("sensitive fixture") },
		orchestrate: func(context.Context, store.LoraAutoBatchCandidate) error { calls++; return nil },
	}
	if _, err := runAutoBatchWorkerCycle(ctx, &cursor, ops); !errors.Is(err, errAutoBatchWorkerPlan) || calls != 0 || err.Error() == "sensitive fixture" {
		t.Fatal(err, calls)
	}
}

func TestAutoBatchWorkerRecoversUnknownAfterPlanningFailure(t *testing.T) {
	for _, recoveryFails := range []bool{false, true} {
		cursor, recovered, submitted := int64(0), 0, 0
		ops := autoBatchWorkerOps{
			next: func(context.Context, int64) (store.LoraAutoBatchCandidate, error) { return store.LoraAutoBatchCandidate{TrainingID: 1}, nil },
			validate: func(context.Context, store.LoraAutoBatchCandidate) error { return nil },
			plan: func(context.Context, store.LoraAutoBatchCandidate) error { return errors.New("synthetic planning failure") },
			recoverUnknown: func(context.Context, store.LoraAutoBatchCandidate) error { recovered++; if recoveryFails { return errors.New("synthetic unknown outcome") }; return nil },
			orchestrate: func(context.Context, store.LoraAutoBatchCandidate) error { submitted++; return nil },
		}
		_, err := runAutoBatchWorkerCycle(context.Background(), &cursor, ops)
		if !errors.Is(err, errAutoBatchWorkerPlan) || errors.Is(err, errAutoBatchWorkerSubmit) != recoveryFails || recovered != 1 || submitted != 0 { t.Fatal(err, recovered, submitted) }
	}
}

func TestAutoBatchWorkerRegistrationIsOptIn(t *testing.T) {
	a := &App{}
	for _, spec := range a.maintenanceWorkerSpecs() {
		if spec.Key == "lora_auto_batch" {
			t.Fatal("worker enabled by default")
		}
	}
	if n, err := a.runLoraAutoBatchWorker(context.Background()); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	a.cfg.LoraAutoBatchWorkerEnabled = true
	found := false
	for _, spec := range a.maintenanceWorkerSpecs() {
		if spec.Key == "lora_auto_batch" {
			found = true
		}
	}
	if !found {
		t.Fatal("opt-in worker missing")
	}
}

func TestAutoBatchWorkerRecoversUnknownWithoutSubmission(t *testing.T) {
	cursor := int64(0)
	submits := 0
	ops := autoBatchWorkerOps{
		next: func(_ context.Context, after int64) (store.LoraAutoBatchCandidate, error) {
			if after > 0 {
				return store.LoraAutoBatchCandidate{}, sql.ErrNoRows
			}
			return store.LoraAutoBatchCandidate{TrainingID: 1}, nil
		},
		validate: func(context.Context, store.LoraAutoBatchCandidate) error { return nil },
		plan:     func(context.Context, store.LoraAutoBatchCandidate) error { return nil },
		orchestrate: func(ctx context.Context, _ store.LoraAutoBatchCandidate) error {
			return runAutoBatch(ctx, "unknown", "batch-fixture-0001", autoBatchOperations{
				lookup:    func(context.Context) (string, error) { return "", sql.ErrNoRows },
				begin:     func(context.Context) (bool, error) { t.Fatal("unknown claimed"); return false, nil },
				submit:    func(context.Context) (string, error) { submits++; return "", nil },
				reconcile: func(context.Context) (bool, error) { return false, nil },
			})
		},
	}
	for i := 0; i < 2; i++ {
		if _, err := runAutoBatchWorkerCycle(context.Background(), &cursor, ops); !errors.Is(err, errAutoBatchWorkerSubmit) {
			t.Fatal(err)
		}
	}
	if submits != 0 {
		t.Fatal("unknown outcome resubmitted")
	}
}

func TestAutoBatchPreparationFailureDoesNotMarkUnknown(t *testing.T) {
	begins, submits, preparations := 0, 0, 0
	ops := autoBatchOperations{
		lookup: func(context.Context) (string, error) { return "", sql.ErrNoRows },
		prepare: func(context.Context) error {
			preparations++
			return errors.New("synthetic transient preparation error")
		},
		begin:     func(context.Context) (bool, error) { begins++; return true, nil },
		submit:    func(context.Context) (string, error) { submits++; return "", nil },
		reconcile: func(context.Context) (bool, error) { return false, nil },
	}
	if err := runAutoBatch(context.Background(), "prepared", "batch-fixture-0001", ops); err == nil || preparations != 1 || begins != 0 || submits != 0 {
		t.Fatal(err, preparations, begins, submits)
	}
	if err := runAutoBatch(context.Background(), "unknown", "batch-fixture-0001", ops); !errors.Is(err, errAutoBatchUnconfirmed) || preparations != 1 || begins != 0 || submits != 0 {
		t.Fatal(err, preparations, begins, submits)
	}
}

func TestAutoBatchExistingBatchRecoveredBeforePreparation(t *testing.T) {
	prepares, begins, submits, reconciles := 0, 0, 0, 0
	ops := autoBatchOperations{
		lookup:    func(context.Context) (string, error) { return "batch-fixture-0001", nil },
		prepare:   func(context.Context) error { prepares++; return nil },
		begin:     func(context.Context) (bool, error) { begins++; return true, nil },
		submit:    func(context.Context) (string, error) { submits++; return "", nil },
		reconcile: func(context.Context) (bool, error) { reconciles++; return true, nil },
	}
	if err := runAutoBatch(context.Background(), "prepared", "batch-fixture-0001", ops); err != nil || prepares != 0 || begins != 1 || submits != 0 || reconciles != 1 {
		t.Fatal(err, prepares, begins, submits, reconciles)
	}
}
