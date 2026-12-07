package store

import (
	"context"
	"time"

	"ai-access-gateway/internal/domain"
)

// RecoverAutoVisionTerminalLease renews the same lease only for an owned,
// confirmed terminal response. The caller must authenticate the response and
// source receipt before calling; this transaction rechecks sources and the
// exact encrypted response. It never requeues or dispatches inference.
func (s *Store) RecoverAutoVisionTerminalLease(ctx context.Context, userID, verificationID int64, workID, token, responseSHA256 string, duration time.Duration) (domain.GPUWork, error) {
	if userID <= 0 || verificationID <= 0 || workID == "" || !gpuLeaseValid(token, duration) || !autoVerificationHash.MatchString(responseSHA256) {
		return domain.GPUWork{}, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.GPUWork{}, err
	}
	defer tx.Rollback()
	resource, work, err := lockGPUWork(ctx, tx, workID)
	if err != nil {
		return work, err
	}
	if work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != userID || work.JobKey != autoVerificationGPUKey(verificationID) || (work.State != domain.GPUWorkHeld && work.State != domain.GPUWorkUncertain) || work.Phase != "running" || work.LeaseToken != token || work.CancellationRequested || work.LeaseUntil == nil || work.ExternalID != domain.GPUInferenceExternalID(workID) || work.InferenceCompletion != "executor_terminal" {
		return work, ErrGPUWorkConflict
	}
	var boundID string
	if err = tx.QueryRowContext(ctx, `SELECT inference_work_id FROM lora_auto_verification_inferences WHERE verification_id=$1 AND user_id=$2`, verificationID, userID).Scan(&boundID); err != nil {
		return work, err
	}
	if boundID != workID {
		return work, ErrGPUWorkConflict
	}
	source, err := readAutoVerificationInferenceSource(ctx, tx, verificationID)
	if err != nil {
		return work, err
	}
	if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, source); err != nil {
		return work, err
	}
	job, err := scanInference(tx.QueryRowContext(ctx, `SELECT `+inferenceStatusColumns+` FROM gpu_inference_requests WHERE id=$1 FOR UPDATE`, workID))
	if err != nil {
		return work, err
	}
	if job.State != "completed" || job.CompletionCode != "executor_terminal" || job.ExecutorID == "" || job.ExecutorGeneration <= 0 || job.CancelRequested || job.LeaseToken != token || job.ResponseStatus < 200 || job.ResponseStatus >= 300 || len(job.ResponseCipher) == 0 || autoFinalizationHash(job.ResponseCipher) != responseSHA256 || job.ResultExpiresAt == nil {
		return work, ErrGPUWorkConflict
	}
	var resultLive, leaseLive, externalPermit bool
	if err = tx.QueryRowContext(ctx, `SELECT $1::timestamptz>clock_timestamp(), $2::timestamptz>clock_timestamp(), EXISTS(SELECT 1 FROM gpu_executor_permits WHERE resource_id=$3 AND state IN ('reserved','running'))`, job.ResultExpiresAt, work.LeaseUntil, resource.ID).Scan(&resultLive, &leaseLive, &externalPermit); err != nil {
		return work, err
	}
	if !resultLive || externalPermit {
		return work, ErrGPUWorkConflict
	}
	if work.State == domain.GPUWorkHeld && leaseLive {
		return work, tx.Commit()
	}
	if leaseLive {
		return work, ErrGPUWorkConflict
	}
	work, err = scanGPUWork(tx.QueryRowContext(ctx, `UPDATE gpu_work SET state='held',lease_until=clock_timestamp()+($2::bigint*interval '1 second'),updated_at=now() WHERE id=$1 RETURNING `+gpuWorkColumns, workID, int64(duration.Seconds())))
	if err != nil {
		return work, err
	}
	if err = gpuEvent(ctx, tx, work.ID, work.State, "terminal_lease_recovered", "Owned executor confirmed completion"); err != nil {
		return work, err
	}
	if err = invalidateGPUObservation(ctx, tx, resource.ID); err != nil {
		return work, err
	}
	return work, tx.Commit()
}
