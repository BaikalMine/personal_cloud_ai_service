package gateway

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

var (
	errAutoBatchWorkerPlan        = errors.New("automatic LoRA batch planning failed")
	errAutoBatchWorkerSubmit      = errors.New("automatic LoRA batch orchestration incomplete")
	errAutoBatchWorkerUnsupported = errors.New("automatic LoRA plan is not supported by v1")
)

type autoBatchWorkerOps struct {
	next           func(context.Context, int64) (store.LoraAutoBatchCandidate, error)
	validate       func(context.Context, store.LoraAutoBatchCandidate) error
	recoverUnknown func(context.Context, store.LoraAutoBatchCandidate) error
	plan           func(context.Context, store.LoraAutoBatchCandidate) error
	orchestrate    func(context.Context, store.LoraAutoBatchCandidate) error
}

// Advance before work so one unavailable owner cannot starve later opt-ins.
// Durable model states, not this in-memory cursor, govern retries and recovery.
func runAutoBatchWorkerCycle(ctx context.Context, cursor *int64, ops autoBatchWorkerOps) (int64, error) {
	candidate, err := ops.next(ctx, *cursor)
	if errors.Is(err, sql.ErrNoRows) && *cursor != 0 {
		*cursor = 0
		candidate, err = ops.next(ctx, 0)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, errAutoBatchWorkerPlan
	}
	*cursor = candidate.TrainingID
	if err := ops.validate(ctx, candidate); err != nil {
		if ops.recoverUnknown != nil {
			if recoveryErr := ops.recoverUnknown(ctx, candidate); recoveryErr != nil {
				return 0, errAutoBatchWorkerSubmit
			}
		}
		return 0, errAutoBatchWorkerUnsupported
	}
	if err := ops.plan(ctx, candidate); err != nil {
		// Planning can fail after an earlier batch committed. Recover only
		// already-unknown submissions; never prepare or enqueue from this path.
		if ops.recoverUnknown != nil {
			if recoveryErr := ops.recoverUnknown(ctx, candidate); recoveryErr != nil {
				return 0, errors.Join(errAutoBatchWorkerPlan, errAutoBatchWorkerSubmit)
			}
		}
		return 0, errAutoBatchWorkerPlan
	}
	if err := ops.orchestrate(ctx, candidate); err != nil {
		return 0, errAutoBatchWorkerSubmit
	}
	return 1, nil
}

func isAutoBatchV1Plan(plan domain.LoraVerificationPlan) bool {
	normalized, err := domain.NormalizeLoraVerificationPlan(plan)
	return err == nil && len(normalized.Cases) == 1 && len(normalized.Weights) == 1 && normalized.Weights[0] == "1"
}

func (a *App) validateAutoBatchWorkerPlan(ctx context.Context, candidate store.LoraAutoBatchCandidate) error {
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, candidate.UserID, candidate.TrainingPublicID)
	if err != nil {
		return err
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(snapshot.PlanCipher, []byte(fmt.Sprintf("lora-auto-plan:v1:%d:%s", candidate.UserID, candidate.TrainingPublicID)))
	if err != nil {
		return errAutoBatchWorkerUnsupported
	}
	defer clear(plain)
	if autoHash(plain) != snapshot.PlanSHA256 {
		return errAutoBatchWorkerUnsupported
	}
	var plan domain.LoraVerificationPlan
	if json.Unmarshal(plain, &plan) != nil || !isAutoBatchV1Plan(plan) {
		return errAutoBatchWorkerUnsupported
	}
	normalized, err := domain.NormalizeLoraVerificationPlan(plan)
	if err != nil {
		return errAutoBatchWorkerUnsupported
	}
	canonical, err := json.Marshal(normalized)
	if err != nil || !bytes.Equal(canonical, plain) {
		return errAutoBatchWorkerUnsupported
	}
	return nil
}

func (a *App) runLoraAutoBatchWorker(ctx context.Context) (int64, error) {
	if !a.cfg.LoraAutoBatchWorkerEnabled {
		return 0, nil
	}
	a.loraAutoBatchWorkerMu.Lock()
	defer a.loraAutoBatchWorkerMu.Unlock()
	return runAutoBatchWorkerCycle(ctx, &a.loraAutoBatchCursor, autoBatchWorkerOps{
		next:           a.store.NextLoraAutoBatchCandidate,
		validate:       a.validateAutoBatchWorkerPlan,
		recoverUnknown: a.recoverUnsupportedAutoBatchUnknown,
		plan: func(ctx context.Context, candidate store.LoraAutoBatchCandidate) error {
			return a.planAutoVerification(ctx, candidate.UserID, candidate.TrainingPublicID)
		},
		orchestrate: func(ctx context.Context, candidate store.LoraAutoBatchCandidate) error {
			return a.orchestrateAutoVerificationSnapshot(ctx, candidate.UserID, candidate.TrainingPublicID)
		},
	})
}

// Legacy plans are never newly staged or submitted; only already-unknown
// operations may be reconciled against a previously committed batch.
func (a *App) recoverUnsupportedAutoBatchUnknown(ctx context.Context, candidate store.LoraAutoBatchCandidate) error {
	models, err := a.store.ListAutoVerificationModelPlans(ctx, candidate.UserID, candidate.TrainingPublicID)
	if err != nil {
		return err
	}
	var failures []error
	for _, model := range models {
		if model.State != "unknown" {
			continue
		}
		batchID, err := a.store.LoraVerificationBatchByRequest(ctx, candidate.UserID, model.RequestID)
		if errors.Is(err, sql.ErrNoRows) {
			failures = append(failures, errAutoBatchUnconfirmed)
			continue
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if batchID != model.BatchID {
			failures = append(failures, store.ErrAutoVerificationConflict)
			continue
		}
		job, err := a.store.LoraTrainingJobByPublicID(ctx, candidate.TrainingPublicID, candidate.UserID, false)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if job.Family == "flux2-klein" {
			if err := a.store.BindLoraAutoInputBatch(ctx, candidate.UserID, candidate.TrainingPublicID, model.ModelID); err != nil { failures = append(failures, err) }
			continue
		}
		matched, err := a.store.ReconcileAutoVerificationSubmission(ctx, candidate.UserID, candidate.TrainingPublicID, model.ModelID)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !matched {
			failures = append(failures, errAutoBatchUnconfirmed)
		}
	}
	return errors.Join(failures...)
}
