package store

import (
	"context"
	"time"

	"ai-access-gateway/internal/domain"
)

// FailAutoVisionInvalidTerminal records an authenticated, unparseable terminal
// response. The caller must authenticate the receipt and response and establish
// the parse failure; this transaction fences their identities and all sources.
func (s *Store) FailAutoVisionInvalidTerminal(ctx context.Context, userID, verificationID int64, workID, token, responseSHA string) error {
	if userID <= 0 || verificationID <= 0 || workID == "" || !gpuLeaseValid(token, time.Minute) || !autoVerificationHash.MatchString(responseSHA) {
		return ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	resource, work, err := lockGPUWork(ctx, tx, workID)
	if err != nil { return err }
	if work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != userID || work.JobKey != autoVerificationGPUKey(verificationID) || work.State != domain.GPUWorkHeld || work.Phase != "running" || work.LeaseToken != token || work.LeaseUntil == nil || work.CancellationRequested || work.ExternalID != domain.GPUInferenceExternalID(workID) || work.InferenceCompletion != "executor_terminal" {
		return ErrGPUWorkConflict
	}
	var binding string
	if err = tx.QueryRowContext(ctx, `SELECT inference_work_id FROM lora_auto_verification_inferences WHERE verification_id=$1 AND user_id=$2`, verificationID, userID).Scan(&binding); err != nil { return err }
	if binding != workID { return ErrGPUWorkConflict }
	source, err := readAutoVerificationInferenceSource(ctx, tx, verificationID)
	if err != nil { return err }
	if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, source); err != nil { return err }
	job, err := scanInference(tx.QueryRowContext(ctx, `SELECT `+inferenceStatusColumns+` FROM gpu_inference_requests WHERE id=$1 FOR UPDATE`, workID))
	if err != nil { return err }
	if job.State != "completed" || job.CompletionCode != "executor_terminal" || job.ExecutorID == "" || job.ExecutorGeneration <= 0 || job.CancelRequested || job.LeaseToken != token || job.ResponseStatus < 200 || job.ResponseStatus >= 300 || len(job.ResponseCipher) == 0 || autoFinalizationHash(job.ResponseCipher) != responseSHA || job.ResultExpiresAt == nil { return ErrGPUWorkConflict }
	var leaseLive, resultLive, permit bool
	if err = tx.QueryRowContext(ctx, `SELECT $1::timestamptz>clock_timestamp(),$2::timestamptz>clock_timestamp(),EXISTS(SELECT 1 FROM gpu_executor_permits WHERE resource_id=$3 AND state IN ('reserved','running'))`, work.LeaseUntil, job.ResultExpiresAt, resource.ID).Scan(&leaseLive, &resultLive, &permit); err != nil { return err }
	if !leaseLive || !resultLive || permit { return ErrGPUWorkConflict }
	result, err := tx.ExecContext(ctx, `UPDATE lora_auto_verifications SET state='failed',result_cipher=''::bytea,revision=revision+1,updated_at=now() WHERE id=$1 AND user_id=$2 AND state='running' AND EXISTS(SELECT 1 FROM gpu_work w WHERE w.id=$3 AND w.state='held' AND w.lease_token=$4 AND w.lease_until>clock_timestamp() AND NOT w.cancellation_requested)`, verificationID, userID, workID, token)
	if err != nil { return err }
	n, err := result.RowsAffected()
	if err != nil { return err }
	if n != 1 { return ErrAutoVerificationConflict }
	return tx.Commit()
}

// AutoVisionFailedTerminal recognizes a committed failure after a gateway
// restart. ReleaseGPUWork still checks terminal evidence and executor permits.
func (s *Store) AutoVisionFailedTerminal(ctx context.Context, workID string) (bool, error) {
	var failed bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_verification_inferences b
	 JOIN lora_auto_verifications v ON v.id=b.verification_id AND v.user_id=b.user_id
	 JOIN gpu_work w ON w.id=b.inference_work_id AND w.user_id=b.user_id AND w.kind='lora_auto_verification' AND w.job_key='lora-auto-verification:'||v.id::text
	 JOIN gpu_inference_requests r ON r.id=w.id AND r.lease_token=w.lease_token
	 WHERE w.id=$1 AND v.state='failed' AND w.inference_completion='executor_terminal' AND r.state='completed' AND r.completion_code='executor_terminal' AND r.executor_id<>'' AND r.executor_generation>0)`, workID).Scan(&failed)
	return failed, err
}
