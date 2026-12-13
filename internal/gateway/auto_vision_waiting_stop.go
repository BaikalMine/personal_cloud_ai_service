package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

// prepareAutoVisionWaitingStop only records a stop intent. It never sends one.
func (a *App) prepareAutoVisionWaitingStop(ctx context.Context, user *User, verificationID int64, workID string, queuedAt time.Time, source store.AutoVerificationInferenceSource) (domain.GPUWork, error) {
	if a == nil || user == nil || !user.PauseMiningForQuickGeneration || a.store == nil || !a.store.GPUAdmissionDurableFenceEnabled() || a.gpuCoordinator == nil || a.mining == nil || !a.cfg.MiningGPUStartPermitEnabled || !a.cfg.MiningFencedCommands || !a.cfg.ComfyGPUGuardRequired || !a.cfg.OllamaGPUGuardRequired {
		return domain.GPUWork{}, errAutoVisionPending
	}
	if err := inference.ProbeAutoVisionReadiness(ctx, a.cfg.InferenceWorkerURL); err != nil {
		return domain.GPUWork{}, errAutoVisionPending
	}
	var work domain.GPUWork
	err := a.store.WithGPUAdmissionGuard(ctx, func() error {
		var err error
		work, err = a.store.EnqueueAutoVisionGPUWorkForMiningPause(ctx, verificationID, user.ID, workID, user.QueuePriority, queuedAt)
		if err != nil {
			return store.GPUAdmissionDefinite(err)
		}
		if work.State != domain.GPUWorkWaiting {
			return store.GPUAdmissionDefinite(errAutoVisionPending)
		}
		prepared, err := a.store.AutoVisionWaitingPreparation(ctx, user.ID, verificationID, workID, source)
		if errors.Is(err, sql.ErrNoRows) {
			capability, capErr := a.mining.GPUStartCapability(ctx)
			if capErr != nil || !capability.DurableStartReceipts {
				return store.GPUAdmissionDefinite(errAutoVisionPending)
			}
			permit, permitErr := a.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource)
			if permitErr != nil || permit.Executor != "vision_mining" || permit.State != "running" || permit.InstanceID != capability.Session {
				return store.GPUAdmissionDefinite(errAutoVisionPending)
			}
			overview := a.miningOverview(ctx, true, false)
			if !overview.Available || !overview.InventoryKnown || !overview.Running || overview.Active == nil || !overview.Active.Enabled || miningUncontrolled(overview) {
				return store.GPUAdmissionDefinite(errAutoVisionPending)
			}
			miner := mining.Request{ScriptPath: overview.Active.ScriptPath, ProcessName: overview.Active.ProcessName}
			hash, hashErr := miningagent.VisionMiningCommandHash(miner)
			if hashErr != nil {
				return store.GPUAdmissionDefinite(errAutoVisionPending)
			}
			lease := domain.QuickGenerationMiningLease{ID: workID + "-mining", GPUWorkID: workID, UserID: user.ID, MinerID: overview.Active.ID, ScriptPath: miner.ScriptPath, ProcessName: miner.ProcessName, ResumeMining: true}
			if _, err = a.store.PrepareWaitingAutoVisionMiningLease(ctx, lease, permit.ID, hash, verificationID, source); err != nil {
				return store.GPUAdmissionDefinite(errAutoVisionPending)
			}
			prepared, err = a.store.AutoVisionWaitingPreparation(ctx, user.ID, verificationID, workID, source)
		}
		if err != nil {
			return store.GPUAdmissionDefinite(fmt.Errorf("%w: preparation lookup: %v", errAutoVisionPending, err))
		}
		if prepared.State == "" {
			capability, err := a.mining.GPUStartCapability(ctx)
			if err != nil || !capability.DurableStartReceipts || capability.Session != prepared.Session {
				return store.GPUAdmissionDefinite(errAutoVisionPending)
			}
			revision, err := a.store.NextMiningCommandRevision(ctx)
			if err != nil {
				return store.GPUAdmissionDefinite(errAutoVisionPending)
			}
			command := mining.FencedCommand{Session: prepared.Session, Revision: revision, Action: "stop", Miner: prepared.Miner}
			if _, err = a.store.PrepareAutoVisionWaitingStop(ctx, user.ID, verificationID, workID, source, command); err != nil {
				return store.GPUAdmissionDefinite(fmt.Errorf("%w: stop intent: %v", errAutoVisionPending, err))
			}
		}
		return nil
	})
	return work, err
}

func (a *App) acquireStoppedAutoVision(ctx context.Context, user *User, verificationID int64, work domain.GPUWork, token string, source store.AutoVerificationInferenceSource) (domain.GPUWork, error) {
	var admitted domain.GPUAdmission
	err := a.store.WithGPUAdmissionGuard(ctx, func() error {
		if work.State == domain.GPUWorkWaiting {
			if err := a.gpuCoordinator.observeExceptMiningLease(ctx, work.ID+"-mining"); err != nil {
				return store.GPUAdmissionDefinite(err)
			}
		}
		var err error
		admitted, err = a.store.AcquirePreparedAutoVisionGPUWork(ctx, work.ID, token, managedGPULeaseDuration, user.ID, verificationID, source)
		if err != nil {
			return store.GPUAdmissionDefinite(err)
		}
		if !admitted.Granted {
			return store.GPUAdmissionDefinite(&gpuAdmissionWait{message: gpuWaitMessage(admitted.WaitCode, admitted.Position)})
		}
		return nil
	})
	return admitted.Work, err
}

// An existing durable intent may be sent once. Every later attempt is lookup
// only, including after cancellation or an ambiguous network response.
func (a *App) advanceAutoVisionWaitingStop(ctx context.Context, userID, verificationID int64, workID string, source store.AutoVerificationInferenceSource) error {
	if a == nil || a.store == nil || a.mining == nil || !a.cfg.MiningGPUStartPermitEnabled || !a.cfg.MiningFencedCommands || !a.cfg.ComfyGPUGuardRequired || !a.cfg.OllamaGPUGuardRequired {
		return errAutoVisionPending
	}
	return a.store.WithGPUAdmissionGuard(ctx, func() error {
		intent, send, err := a.store.ClaimAutoVisionWaitingStop(ctx, userID, verificationID, workID, source)
		if err != nil {
			return errAutoVisionPending
		}
		if intent.State == "confirmed" {
			return nil
		}
		command := mining.FencedCommand{Session: intent.Session, Revision: intent.Revision, Action: "stop", Miner: intent.Miner}
		var receipt mining.DurableStopReceipt
		if send {
			receipt, err = a.mining.SendDurableStop(ctx, command)
		} else {
			receipt, err = a.mining.LookupDurableStop(ctx, command)
		}
		if err != nil || receipt.State != "stopped" || receipt.CommandSHA256 != intent.CommandSHA256 {
			return errAutoVisionPending
		}
		if err = a.store.ConfirmAutoVisionWaitingStop(ctx, userID, verificationID, workID, receipt); err != nil {
			return errAutoVisionPending
		}
		return nil
	})
}
