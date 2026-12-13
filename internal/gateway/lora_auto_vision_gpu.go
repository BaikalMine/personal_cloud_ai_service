package gateway

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/store"
)

var errAutoVisionGPUDisabled = errors.New("automatic vision GPU admission is disabled or unavailable")

func autoVisionAdmissionConfigured(cfg Config, user *User) bool {
	return cfg.LoraAutoVisionGPUEnabled && cfg.ComfyGPUGuardRequired && cfg.OllamaGPUGuardRequired && cfg.MiningFencedCommands && user != nil && !user.PauseMiningForQuickGeneration
}

// admitAutoVision is explicit and never used by the generic admission path.
// Its caller persists and reuses workID and token across ambiguous outcomes.
// Mining pause for this kind is not implemented, so it is rejected here.
func (g *gpuCoordinator) admitAutoVision(ctx context.Context, verificationID int64, workID, token string, user *User, queuedAt time.Time) (domain.GPUWork, error) {
	if g == nil || g.app == nil || g.app.store == nil || !autoVisionAdmissionConfigured(g.app.cfg, user) || verificationID <= 0 || workID == "" || token == "" {
		return domain.GPUWork{}, errAutoVisionGPUDisabled
	}
	if err := inference.ProbeAutoVisionReadiness(ctx, g.app.cfg.InferenceWorkerURL); err != nil {
		return domain.GPUWork{}, &gpuAdmissionWait{message: "Ожидаем готовности исполнителя оценки."}
	}
	var work domain.GPUWork
	err := g.app.store.WithGPUAdmissionGuard(ctx, func() error {
		var err error
		work, err = g.app.store.EnqueueAutoVisionGPUWork(ctx, verificationID, user.ID, workID, user.QueuePriority, queuedAt)
		if err != nil {
			return err
		}
		// Only an expired, pre-dispatch fence with no inference row may be retried.
		if work.State == domain.GPUWorkReleased && work.InferenceCompletion == "request_not_dispatched" && work.ExternalID == "" && (work.Phase == "reserved" || work.Phase == "resources_ready") {
			work, err = g.app.store.RetryGPUWork(ctx, work.ID)
			if err != nil {
				return err
			}
		}
		if work.State != domain.GPUWorkWaiting && (work.State != domain.GPUWorkHeld || work.LeaseToken != token) {
			return store.ErrGPUWorkConflict
		}
		if _, err = g.app.store.ActiveGPUWork(ctx, work.ResourceID); errors.Is(err, sql.ErrNoRows) {
			if err = g.app.fenceMiningBeforeGPU(ctx, store.AutoVerificationGPUKind, user); err != nil {
				return err
			}
			if err = g.observe(ctx); err != nil && !errors.Is(err, store.ErrGPUWorkConflict) {
				return err
			}
		} else if err != nil {
			return err
		}
		admission, err := g.app.store.AcquireGPUWork(ctx, work.ID, token, managedGPULeaseDuration)
		if err != nil {
			return err
		}
		work = admission.Work
		if !admission.Granted {
			return &gpuAdmissionWait{message: gpuWaitMessage(admission.WaitCode, admission.Position)}
		}
		return nil
	})
	return work, err
}

type autoVisionRecoveryAction int

const (
	autoVisionRecoveryHold autoVisionRecoveryAction = iota
	autoVisionRecoveryHeartbeat
	autoVisionRecoveryRelease
)

func isAutoVisionPreDispatchFence(work domain.GPUWork) bool {
	return work.Kind == store.AutoVerificationGPUKind && work.State == domain.GPUWorkUncertain && work.InferenceCompletion == "request_not_dispatched" && work.ExternalID == "" && (work.Phase == "reserved" || work.Phase == "resources_ready")
}

// Classification never treats elapsed time, a missing response, or a failed
// source check as proof of GPU quiescence.
func classifyAutoVisionRecovery(work domain.GPUWork, request *domain.GPUInference) (autoVisionRecoveryAction, string) {
	if request != nil && request.ID == work.ID && request.CompletionCode == work.InferenceCompletion {
		switch request.State {
		case "not_dispatched":
			if request.CompletionCode == "request_not_dispatched" {
				return autoVisionRecoveryRelease, request.CompletionCode
			}
		case "stopped":
			if request.CompletionCode == "executor_stopped" && request.ExecutorID != "" {
				return autoVisionRecoveryRelease, request.CompletionCode
			}
		case "completed":
			// A valid result remains under lease for the finalizer unless cancelled.
			if request.CompletionCode == "executor_terminal" && (work.CancellationRequested || request.CancelRequested) {
				return autoVisionRecoveryRelease, request.CompletionCode
			}
		}
	}
	if work.State == domain.GPUWorkHeld && !work.CancellationRequested {
		return autoVisionRecoveryHeartbeat, ""
	}
	return autoVisionRecoveryHold, ""
}

// Recovery is invoked for an existing active work item even when admission is
// disabled. No-request and uncertain states remain fenced for operator or
// future owned-executor recovery; this function never starts model work.
func (g *gpuCoordinator) reconcileAutoVisionGPU(ctx context.Context, work domain.GPUWork) error {
	if g == nil || g.app == nil || g.app.store == nil || work.Kind != store.AutoVerificationGPUKind {
		return errAutoVisionGPUDisabled
	}
	if g.app.cfg.MiningGPUStartPermitEnabled {
		pending, err := g.app.store.HasGPUMiningPreparation(ctx, work.ID)
		if err != nil {
			return err
		}
		if pending {
			confirmed, err := g.app.store.AutoVisionPreparedStopConfirmed(ctx, work.ID)
			if err != nil {
				return err
			}
			if !confirmed {
				return nil
			}
			_, err = g.app.store.GPUInference(ctx, work.ID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
	request, err := g.app.store.GPUInference(ctx, work.ID)
	var ptr *domain.GPUInference
	if err == nil {
		ptr = &request
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	} else {
		if isAutoVisionPreDispatchFence(work) {
			return g.release(ctx, store.AutoVerificationGPUKind, work.JobKey, "request_not_dispatched")
		}
		fenced, changed, fenceErr := g.app.store.FenceExpiredGPUInferenceReservation(ctx, work.ID)
		if fenceErr != nil {
			return fenceErr
		}
		if changed {
			return g.release(ctx, store.AutoVerificationGPUKind, fenced.JobKey, "request_not_dispatched")
		}
	}
	if ptr != nil && request.State == "completed" && request.CompletionCode == "executor_terminal" {
		finalized, finalErr := g.app.store.AutoVisionFinalized(ctx, work.ID)
		if finalErr != nil {
			return finalErr
		}
		if finalized {
			return g.release(ctx, store.AutoVerificationGPUKind, work.JobKey, "executor_terminal")
		}
		failed, failErr := g.app.store.AutoVisionFailedTerminal(ctx, work.ID)
		if failErr != nil {
			return failErr
		}
		if failed {
			return g.release(ctx, store.AutoVerificationGPUKind, work.JobKey, "executor_terminal")
		}
	}
	if ptr != nil && (!request.Settled() || request.State == "completed") {
		request, err = g.app.store.CancelInactiveAutoVisionInference(ctx, work.ID)
		if err != nil {
			return err
		}
		ptr = &request
		work, err = g.app.store.GPUWork(ctx, work.ID)
		if err != nil {
			return err
		}
	}
	action, code := classifyAutoVisionRecovery(work, ptr)
	switch action {
	case autoVisionRecoveryRelease:
		if err := g.app.store.FinishAutoVisionWithoutResult(ctx, work.ID); err != nil {
			return err
		}
		return g.release(ctx, store.AutoVerificationGPUKind, work.JobKey, code)
	case autoVisionRecoveryHeartbeat:
		ok, err := g.app.store.HeartbeatGPUWork(ctx, work.ID, work.LeaseToken, managedGPULeaseDuration)
		if err != nil {
			return err
		}
		if !ok {
			return store.ErrGPUWorkConflict
		}
		return nil
	default:
		return nil
	}
}
