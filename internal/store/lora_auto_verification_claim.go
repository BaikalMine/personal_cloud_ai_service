package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"ai-access-gateway/internal/domain"
)

// ClaimOwnedAutoVerification is an explicit, non-polling path. The caller must
// authenticate the receipt before dispatch and settle a rejected claim as
// request_not_dispatched. The normal worker's claim remains fail-closed.
func (s *Store) ClaimOwnedAutoVerification(ctx context.Context, id, token string, executor domain.GPUInferenceExecutor) (domain.GPUInference, int64, int64, error) {
	if id == "" || !gpuLeaseValid(token, time.Minute) || !validInferenceExecutor(executor) {
		return domain.GPUInference{}, 0, 0, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.GPUInference{}, 0, 0, err
	}
	defer tx.Rollback()
	_, work, err := lockGPUWork(ctx, tx, id)
	if err != nil {
		return domain.GPUInference{}, 0, 0, err
	}
	if err = checkInferenceExecutor(ctx, tx, executor); err != nil {
		return domain.GPUInference{}, 0, 0, err
	}
	job, err := scanInference(tx.QueryRowContext(ctx, `SELECT `+inferenceStatusColumns+` FROM gpu_inference_requests WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return job, 0, 0, err
	}
	if job.State != "queued" || work.Kind != AutoVerificationGPUKind || work.State != domain.GPUWorkHeld || work.LeaseUntil == nil || work.LeaseToken != job.LeaseToken || work.ExternalID != domain.GPUInferenceExternalID(id) || work.Phase != "dispatching" || work.InferenceCompletion != "" {
		return job, 0, 0, ErrGPUWorkConflict
	}
	var live bool
	if err = tx.QueryRowContext(ctx, `SELECT $1::timestamptz>clock_timestamp()`, work.LeaseUntil).Scan(&live); err != nil {
		return job, 0, 0, err
	}
	if !live {
		return job, 0, 0, ErrGPUWorkConflict
	}
	var verificationID, userID int64
	err = tx.QueryRowContext(ctx, `SELECT verification_id,user_id FROM lora_auto_verification_inferences WHERE inference_work_id=$1`, id).Scan(&verificationID, &userID)
	allowed := err == nil && work.UserID != nil && *work.UserID == userID && work.JobKey == autoVerificationGPUKey(verificationID) && !work.CancellationRequested && !job.CancelRequested && job.CreatedAt.After(time.Now().Add(-24*time.Hour))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return job, 0, 0, err
	}
	if allowed {
		source, e := readAutoVerificationInferenceSource(ctx, tx, verificationID)
		if e == nil {
			e = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, source)
		}
		if e != nil && !errors.Is(e, ErrGPUWorkConflict) && !errors.Is(e, ErrGPUWorkInput) && !errors.Is(e, sql.ErrNoRows) {
			return job, 0, 0, e
		}
		allowed = e == nil
	}
	if !allowed {
		job, err = finishQueuedInference(ctx, tx, id)
		if err != nil {
			return job, 0, 0, err
		}
		return job, 0, 0, tx.Commit()
	}
	job, err = scanInference(tx.QueryRowContext(ctx, `UPDATE gpu_inference_requests SET state='running',run_token=$2,started_at=now(),executor_id=$3,executor_generation=$4 WHERE id=$1 AND state='queued' AND EXISTS(SELECT 1 FROM gpu_work w WHERE w.id=$1 AND w.state='held' AND w.lease_token=gpu_inference_requests.lease_token AND w.lease_until>clock_timestamp() AND NOT w.cancellation_requested) RETURNING `+inferenceColumns, id, token, executor.ID, executor.Generation))
	if errors.Is(err, sql.ErrNoRows) {
		return job, 0, 0, ErrGPUWorkConflict
	}
	if err != nil {
		return job, 0, 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gpu_work SET phase='running',updated_at=now() WHERE id=$1`, id); err != nil {
		return job, 0, 0, err
	}
	if err = gpuEvent(ctx, tx, id, work.State, "inference_dispatching", token); err != nil {
		return job, 0, 0, err
	}
	return job, verificationID, userID, tx.Commit()
}

// AutoVisionExecutionLeaseLive is a pre-dispatch and execution-time fence;
// losing the lease is not itself evidence that the executor has stopped.
func (s *Store) AutoVisionExecutionLeaseLive(ctx context.Context, id, lease, run string) (bool, error) {
	if id == "" || lease == "" || run == "" { return false, ErrGPUWorkInput }
	var live bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gpu_work w JOIN gpu_inference_requests r ON r.id=w.id WHERE w.id=$1 AND w.kind='lora_auto_verification' AND w.state='held' AND w.phase='running' AND w.lease_token=$2 AND w.lease_until>clock_timestamp() AND NOT w.cancellation_requested AND r.lease_token=$2 AND r.run_token=$3 AND r.state='running' AND NOT r.cancel_requested)`, id, lease, run).Scan(&live)
	return live, err
}
