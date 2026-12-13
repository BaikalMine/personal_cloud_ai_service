package gateway

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/mining"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

// A new intent gets one send right; an existing sent intent is lookup-only.
// A confirmed start retires the pause obligation without claiming the process
// is still alive (a later manual stop must not trigger another start).
func (a *App) reconcileAutoVisionResumeReceipt(ctx context.Context, lease domain.QuickGenerationMiningLease) error {
	if a == nil || a.store == nil || a.mining == nil || !a.cfg.MiningGPUStartPermitEnabled || lease.GPUWorkID == "" || !lease.ResumeReady {
		return errAutoVisionPending
	}
	intent, verificationID, err := a.store.AutoVisionResumeForRecovery(ctx, lease.UserID, lease.GPUWorkID)
	if errors.Is(err, sql.ErrNoRows) && verificationID > 0 {
		return a.beginAutoVisionResume(ctx, lease, verificationID)
	}
	if err != nil {
		return errAutoVisionPending
	}
	if intent.State == "confirmed" {
		return a.store.CompleteAutoVisionResume(ctx, lease.UserID, lease.GPUWorkID)
	}
	if intent.State != "sent" {
		return errAutoVisionPending
	}
	receipt, err := a.mining.LookupDurableGPUStartReceipt(ctx, intent.Session, intent.Revision, intent.CommandSHA256)
	if err != nil || receipt.State != "started" {
		return errAutoVisionPending
	}
	if err = a.store.ConfirmAutoVisionResume(ctx, lease.UserID, verificationID, lease.GPUWorkID, receipt); err != nil {
		return errAutoVisionPending
	}
	return a.store.CompleteAutoVisionResume(ctx, lease.UserID, lease.GPUWorkID)
}

// Persist the send right before network I/O. The permit, rather than a live
// database connection, prevents overlapping GPU execution after delivery.
func (a *App) beginAutoVisionResume(ctx context.Context, lease domain.QuickGenerationMiningLease, verificationID int64) error {
	if a.gpuCoordinator == nil || !a.cfg.MiningFencedCommands || !a.cfg.ComfyGPUGuardRequired || !a.cfg.OllamaGPUGuardRequired {
		return errAutoVisionPending
	}
	capability, err := a.mining.GPUStartCapability(ctx)
	if err != nil {
		return errAutoVisionPending
	}
	request := mining.Request{ScriptPath: lease.ScriptPath, ProcessName: lease.ProcessName}
	hash, err := miningagent.VisionMiningCommandHash(request)
	if err != nil {
		return err
	}
	var id [16]byte
	var token [32]byte
	if _, err = rand.Read(id[:]); err != nil {
		return err
	}
	if _, err = rand.Read(token[:]); err != nil {
		return err
	}
	revision, err := a.store.NextMiningCommandRevision(ctx)
	if err != nil {
		return err
	}
	command := mining.DurableGPUStartCommand{Session: capability.Session, Revision: revision, Miner: request,
		Permit: mining.GPUStartPermit{ID: hex.EncodeToString(id[:]), InstanceID: capability.Session, Token: hex.EncodeToString(token[:]), CommandSHA256: hash}}
	var send bool
	err = a.store.WithGPUAdmissionGuard(ctx, func() error {
		if err := a.gpuCoordinator.observe(ctx); err != nil {
			return store.GPUAdmissionDefinite(err)
		}
		if _, err := a.store.PrepareAutoVisionResume(ctx, lease.UserID, verificationID, lease.GPUWorkID, command); err != nil {
			return store.GPUAdmissionDefinite(err)
		}
		_, claimed, err := a.store.ClaimAutoVisionResumeSend(ctx, lease.UserID, verificationID, lease.GPUWorkID, command)
		send = claimed
		return store.GPUAdmissionDefinite(err)
	})
	if err != nil || !send {
		return errAutoVisionPending
	}
	receipt, err := a.mining.SendDurableGPUStart(ctx, command)
	if err != nil {
		return errAutoVisionPending
	}
	if err = a.store.ConfirmAutoVisionResume(ctx, lease.UserID, verificationID, lease.GPUWorkID, receipt); err != nil {
		return err
	}
	return a.store.CompleteAutoVisionResume(ctx, lease.UserID, lease.GPUWorkID)
}
