package gateway

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

var errTrainingMiningStopPending = &gpuAdmissionWait{message: "Ожидаем подтверждения остановки майнера перед обучением LoRA."}

func (a *App) trainingMiningStopEnabled() bool {
	return a != nil && a.store.GPUAdmissionDurableFenceEnabled() && a.cfg.MiningGPUStartPermitEnabled &&
		a.cfg.MiningFencedCommands && a.cfg.ComfyGPUGuardRequired && a.cfg.OllamaGPUGuardRequired && a.mining.Configured()
}

func (a *App) checkpointComparisonAvailable(user *User) bool {
	return a.trainingMiningStopEnabled() || (a != nil && user != nil && user.Role == "admin" && os.Getenv("LORA_CHECKPOINT_COMPARISON_ADMIN_PILOT") == "1" &&
		a.gpuCoordinator != nil && a.cfg.MiningFencedCommands && a.mining.Configured() && a.systemMonitor.Configured())
}

// Pilot uses the existing Gateway training lease and the fenced miner, not the
// staged executor-permit schema. Confirm physical idleness before submission.
func (a *App) verifyCheckpointPilotGPU(ctx context.Context) error {
	overview := a.miningOverview(ctx, true, false)
	if !overview.Available || !overview.InventoryKnown || overview.Running || miningUncontrolled(overview) {
		return errors.New("Windows-agent не подтвердил остановку майнинга")
	}
	metrics, err := a.systemMonitor.System(ctx)
	if err != nil || !idleMiningGPU(metrics, time.Now()) {
		return errors.New("монитор Windows не подтвердил свободную GPU")
	}
	return nil
}

func (a *App) prepareTrainingMiningStop(ctx context.Context, job domain.LoraTrainingJob, user *User) error {
	var command mining.FencedCommand
	err := a.store.WithGPUAdmissionGuard(ctx, func() error {
		// This callback does not send anything to the agent. Any committed stop
		// record has its own recovery rules and may never grant a second send.
		var err error
		command, err = a.claimTrainingMiningStop(ctx, job, user)
		return store.GPUAdmissionDefinite(err)
	})
	if err != nil {
		return err
	}
	if command.Revision != 0 {
		// Ownership is already persisted. The agent also authenticates the
		// exact session, revision and profile before touching the process.
		receipt, err := a.mining.SendDurableStop(ctx, command)
		if err != nil || a.store.ConfirmTrainingMiningStop(ctx, job.ID, receipt) != nil {
			return errTrainingMiningStopPending
		}
	}
	return a.confirmPendingTrainingMiningStop(ctx, job.ID)
}

func (a *App) claimTrainingMiningStop(ctx context.Context, job domain.LoraTrainingJob, user *User) (mining.FencedCommand, error) {
	var empty mining.FencedCommand
	if _, err := a.store.TrainingMiningStop(ctx, job.ID); err == nil {
		return empty, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return empty, err
	}
	if _, err := a.store.ActiveGPUWork(ctx, domain.GPUPrimaryResource); err == nil {
		return empty, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return empty, err
	}
	permit, err := a.store.ActiveGPUExecutorPermit(ctx, domain.GPUPrimaryResource)
	if errors.Is(err, sql.ErrNoRows) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	if permit.Executor != "vision_mining" {
		return empty, nil
	}
	if permit.State != "running" {
		return empty, errTrainingMiningStopPending
	}
	if a.probeComfyGPUGuard(ctx) != nil || inference.ProbeOwnedOllamaReadiness(ctx, a.cfg.InferenceWorkerURL) != nil {
		return empty, errTrainingMiningStopPending
	}
	capability, err := a.mining.GPUStartCapability(ctx)
	if err != nil || !capability.DurableStartReceipts || capability.Session != permit.InstanceID {
		return empty, errTrainingMiningStopPending
	}
	overview := a.miningOverview(ctx, true, false)
	if !overview.Available || !overview.InventoryKnown || !overview.Running || overview.Active == nil || !overview.Active.Enabled || miningUncontrolled(overview) {
		return empty, errTrainingMiningStopPending
	}
	request := mining.Request{ScriptPath: overview.Active.ScriptPath, ProcessName: overview.Active.ProcessName}
	digest, err := miningagent.VisionMiningCommandHash(request)
	if err != nil {
		return empty, err
	}
	work, err := a.store.EnqueueGPUWork(ctx, domain.GPUWorkRequest{ID: newRequestID(), ResourceID: domain.GPUPrimaryResource, Kind: domain.GPUWorkTraining, JobKey: job.PublicID, UserID: user.ID, Priority: user.QueuePriority, QueuedAt: job.CreatedAt})
	if err != nil {
		return empty, err
	}
	revision, err := a.store.NextMiningCommandRevision(ctx)
	if err != nil {
		return empty, err
	}
	command := mining.FencedCommand{Session: capability.Session, Revision: revision, Action: "stop", Miner: request}
	lease := domain.QuickGenerationMiningLease{ID: newRequestID(), CorrelationID: correlationIDFromContext(ctx), LoraTrainingJobID: job.ID, UserID: user.ID, MinerID: overview.Active.ID, ScriptPath: request.ScriptPath, ProcessName: request.ProcessName, ResumeMining: true}
	if err := a.store.ClaimTrainingMiningStop(ctx, job, work.ID, permit.ID, digest, lease, command); err != nil {
		if errors.Is(err, store.ErrGPUWorkConflict) || errors.Is(err, sql.ErrNoRows) {
			return empty, errTrainingMiningStopPending
		}
		return empty, err
	}
	return command, nil
}

// Recovery is lookup-only, including after cancellation. An empty queue or
// missing reply is never proof that a previously authorized stop has settled.
func (a *App) confirmPendingTrainingMiningStop(ctx context.Context, jobID int64) error {
	stop, err := a.store.TrainingMiningStop(ctx, jobID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if stop.Confirmed {
		return nil
	}
	receipt, err := a.mining.LookupDurableStop(ctx, stop.Command)
	if err != nil {
		return errTrainingMiningStopPending
	}
	if err := a.store.ConfirmTrainingMiningStop(ctx, jobID, receipt); err != nil {
		return errTrainingMiningStopPending
	}
	return nil
}

// Called only for a confirmed stop, after the training GPU lease is released.
func (a *App) resumeTrainingMining(ctx context.Context, lease domain.QuickGenerationMiningLease) bool {
	if err := a.store.MarkQuickGenerationMiningLeaseReady(ctx, lease.ID); err != nil {
		return false
	}
	resume, err := a.store.TrainingMiningResume(ctx, lease.LoraTrainingJobID)
	if err == nil {
		receipt, err := a.mining.LookupDurableGPUStartReceipt(ctx, resume.Session, resume.Revision, resume.Digest)
		return err == nil && a.store.CompleteTrainingMiningResume(ctx, lease, receipt) == nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false
	}
	capability, err := a.mining.GPUStartCapability(ctx)
	if err != nil || !capability.DurableStartReceipts {
		return false
	}
	request := mining.Request{ScriptPath: lease.ScriptPath, ProcessName: lease.ProcessName}
	digest, err := miningagent.VisionMiningCommandHash(request)
	if err != nil {
		return false
	}
	var id [16]byte
	var token [32]byte
	if _, err := rand.Read(id[:]); err != nil {
		return false
	}
	if _, err := rand.Read(token[:]); err != nil {
		return false
	}
	revision, err := a.store.NextMiningCommandRevision(ctx)
	if err != nil {
		return false
	}
	command := mining.DurableGPUStartCommand{Session: capability.Session, Revision: revision, Miner: request, Permit: mining.GPUStartPermit{
		ID: hex.EncodeToString(id[:]), InstanceID: capability.Session, Token: hex.EncodeToString(token[:]), CommandSHA256: digest,
	}}
	err = a.store.WithGPUAdmissionGuard(ctx, func() error {
		if err := a.gpuCoordinator.observe(ctx); err != nil {
			return store.GPUAdmissionDefinite(err)
		}
		return store.GPUAdmissionDefinite(a.store.ClaimTrainingMiningResume(ctx, lease, command))
	})
	if err != nil {
		return false
	}
	receipt, err := a.mining.SendDurableGPUStart(ctx, command)
	return err == nil && a.store.CompleteTrainingMiningResume(ctx, lease, receipt) == nil
}
