package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/inference"
	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

type autoVisionFinalResult struct {
	Version         int                                        `json:"version"`
	Status          string                                     `json:"status"`
	GenerationJobID string                                     `json:"generation_job_id"`
	MediaID         int64                                      `json:"media_id"`
	Assessment      promptassistant.LoraVerificationAssessment `json:"assessment"`
}

func autoVisionFinalAAD(userID, verificationID int64, workID string) []byte {
	return []byte(fmt.Sprintf("gateway:lora-auto-vision-final:v1:%d:%d:%s", userID, verificationID, workID))
}

func (a *App) decodeAutoVisionFinal(userID, verificationID int64, workID string, saved store.AutoVerificationFinalization) (autoVisionFinalResult, error) {
	var result autoVisionFinalResult
	plain, err := a.contentCipher.DecryptBytesWithAAD(saved.ResultCipher, autoVisionFinalAAD(userID, verificationID, workID))
	if err != nil {
		return result, errAutoVisionSource
	}
	defer clear(plain)
	if autoVisionHash(plain) != saved.ResultSHA256 || json.Unmarshal(plain, &result) != nil || result.Version != 1 || result.Status != "needs_review" || result.Assessment.Status != "needs_review" || result.GenerationJobID == "" || result.MediaID <= 0 {
		return autoVisionFinalResult{}, errAutoVisionSource
	}
	return result, nil
}

// finalizeAutoVision is explicitly invoked; it is not registered as a worker.
// The lease is held until the result is durable. A release error may be retried
// with the same identity and lease token without rerunning inference.
func (a *App) finalizeAutoVision(ctx context.Context, userID, verificationID int64, workID, lease string) (autoVisionFinalResult, error) {
	var empty autoVisionFinalResult
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 || verificationID <= 0 || workID == "" || lease == "" {
		return empty, errAutoVisionSource
	}
	saved, err := a.store.ReadAutoVerificationFinalization(ctx, userID, verificationID, workID, lease)
	if errors.Is(err, sql.ErrNoRows) {
		binding, bindErr := a.store.AutoVerificationInference(ctx, userID, verificationID)
		if bindErr != nil {
			if existing, readErr := a.store.ReadAutoVerificationFinalization(ctx, userID, verificationID, workID, lease); readErr == nil {
				return a.finishAutoVisionLease(ctx, userID, verificationID, workID, lease, existing)
			}
			return empty, bindErr
		}
		if binding.WorkID != workID {
			return empty, store.ErrAutoVerificationConflict
		}
		job, jobErr := a.store.GPUInference(ctx, workID)
		if jobErr != nil {
			return empty, jobErr
		}
		if job.LeaseToken != lease || job.State != "completed" || job.CompletionCode != "executor_terminal" || len(job.ResponseCipher) == 0 {
			return empty, store.ErrAutoVerificationConflict
		}
		responseHash := autoVisionHash(job.ResponseCipher)
		client := inference.NewClient(a.store, a.contentCipher)
		assessment, recoverErr := client.RecoverAutoVerification(ctx, userID, verificationID)
		if recoverErr != nil {
			// Another finalizer may have committed between the first read and recovery.
			if existing, readErr := a.store.ReadAutoVerificationFinalization(ctx, userID, verificationID, workID, lease); readErr == nil {
				return a.finishAutoVisionLease(ctx, userID, verificationID, workID, lease, existing)
			}
			if errors.Is(recoverErr, inference.ErrInvalidAutoVerificationResult) {
				if _, err = a.store.RecoverAutoVisionTerminalLease(ctx, userID, verificationID, workID, lease, responseHash, managedGPULeaseDuration); err != nil { return empty, err }
				if err = a.store.FailAutoVisionInvalidTerminal(ctx, userID, verificationID, workID, lease, responseHash); err != nil { return empty, err }
				if a.gpuCoordinator != nil {
					if err = a.gpuCoordinator.release(ctx, store.AutoVerificationGPUKind, fmt.Sprintf("lora-auto-verification:%d", verificationID), "executor_terminal"); err != nil { return empty, err }
				}
				return empty, errAutoVisionSource
			}
			return empty, recoverErr
		}
		if assessment.Status != "needs_review" || assessment.Execution != promptassistant.ExecutionCompleted {
			return empty, errAutoVisionSource
		}
		job, jobErr = a.store.GPUInference(ctx, workID)
		if jobErr != nil {
			return empty, jobErr
		}
		if job.LeaseToken != lease || job.State != "completed" || job.CompletionCode != "executor_terminal" || len(job.ResponseCipher) == 0 || autoVisionHash(job.ResponseCipher) != responseHash {
			return empty, store.ErrAutoVerificationConflict
		}
		if _, err = a.store.RecoverAutoVisionTerminalLease(ctx, userID, verificationID, workID, lease, responseHash, managedGPULeaseDuration); err != nil { return empty, err }
		result := autoVisionFinalResult{Version: 1, Status: "needs_review", GenerationJobID: binding.Source.GenerationJobID, MediaID: binding.Source.MediaID, Assessment: assessment}
		plain, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			return empty, marshalErr
		}
		defer clear(plain)
		cipher, cipherErr := a.contentCipher.EncryptBytesWithAAD(plain, autoVisionFinalAAD(userID, verificationID, workID))
		if cipherErr != nil {
			return empty, cipherErr
		}
		defer clear(cipher)
		_, err = a.store.FinalizeAutoVerification(ctx, userID, verificationID, workID, lease, responseHash, autoVisionHash(plain), cipher)
		if err != nil {
			return empty, err
		}
		saved, err = a.store.ReadAutoVerificationFinalization(ctx, userID, verificationID, workID, lease)
	}
	if err != nil {
		return empty, err
	}
	return a.finishAutoVisionLease(ctx, userID, verificationID, workID, lease, saved)
}

func (a *App) finishAutoVisionLease(ctx context.Context, userID, verificationID int64, workID, lease string, saved store.AutoVerificationFinalization) (autoVisionFinalResult, error) {
	var empty autoVisionFinalResult
	result, err := a.decodeAutoVisionFinal(userID, verificationID, workID, saved)
	if err != nil {
		return empty, err
	}
	work, err := a.store.GPUWork(ctx, workID)
	if err != nil {
		return empty, err
	}
	if work.UserID == nil || *work.UserID != userID || work.Kind != store.AutoVerificationGPUKind {
		return empty, store.ErrAutoVerificationConflict
	}
	if work.State == domain.GPUWorkReleased && work.LeaseToken == "" {
		return result, nil
	}
	if work.State != domain.GPUWorkHeld || work.LeaseToken != lease {
		return empty, store.ErrAutoVerificationConflict
	}
	resource, err := a.store.GPUResource(ctx, work.ResourceID)
	if err != nil {
		return empty, err
	}
	_, err = a.store.ReleaseGPUWork(ctx, workID, lease, domain.GPUReleaseEvidence{Code: "executor_terminal", ResourceRevision: resource.Revision})
	if err != nil {
		current, readErr := a.store.GPUWork(ctx, workID)
		if readErr != nil || current.UserID == nil || *current.UserID != userID || current.Kind != store.AutoVerificationGPUKind || current.State != domain.GPUWorkReleased || current.LeaseToken != "" {
			return empty, err
		}
	}
	return result, nil
}
