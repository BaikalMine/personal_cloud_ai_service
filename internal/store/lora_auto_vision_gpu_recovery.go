package store

import (
	"context"
	"database/sql"
	"errors"

	"ai-access-gateway/internal/domain"
)

// CancelInactiveAutoVisionInference fences a queued request when its owner,
// source or permissions are no longer valid. A running request is only asked
// to cancel; physical quiescence must still be proven by the owned executor.
func (s *Store) CancelInactiveAutoVisionInference(ctx context.Context, id string) (domain.GPUInference, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.GPUInference{}, err
	}
	defer tx.Rollback()
	_, work, err := lockGPUWork(ctx, tx, id)
	if err != nil {
		return domain.GPUInference{}, err
	}
	if work.Kind != AutoVerificationGPUKind {
		return domain.GPUInference{}, ErrGPUWorkInput
	}
	job, err := scanInference(tx.QueryRowContext(ctx, `SELECT `+inferenceStatusColumns+` FROM gpu_inference_requests WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return job, err
	}
	if job.State == "not_dispatched" || job.State == "stopped" {
		return job, tx.Commit()
	}
	var verificationID, userID int64
	err = tx.QueryRowContext(ctx, `SELECT verification_id,user_id FROM lora_auto_verification_inferences WHERE inference_work_id=$1`, id).Scan(&verificationID, &userID)
	active := err == nil && work.UserID != nil && *work.UserID == userID && work.JobKey == autoVerificationGPUKey(verificationID) && !work.CancellationRequested && !job.CancelRequested
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return job, err
	}
	if active && job.State == "completed" {
		var finalized bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_verification_finalizations f JOIN lora_auto_verifications v ON v.id=f.verification_id WHERE f.verification_id=$1 AND f.inference_work_id=$2 AND v.state='needs_review')`, verificationID, id).Scan(&finalized); err != nil {
			return job, err
		}
		if finalized {
			return job, tx.Commit()
		}
	}
	if active {
		source, sourceErr := readAutoVerificationInferenceSource(ctx, tx, verificationID)
		if sourceErr == nil {
			sourceErr = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, source)
		}
		if sourceErr != nil && !errors.Is(sourceErr, ErrGPUWorkConflict) && !errors.Is(sourceErr, ErrGPUWorkInput) && !errors.Is(sourceErr, sql.ErrNoRows) {
			return job, sourceErr
		}
		active = sourceErr == nil
	}
	if active {
		return job, tx.Commit()
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gpu_inference_requests SET cancel_requested=true WHERE id=$1`, id); err != nil {
		return job, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gpu_work SET cancellation_requested=true,updated_at=now() WHERE id=$1 AND state IN ('held','uncertain')`, id); err != nil {
		return job, err
	}
	if job.State == "queued" {
		job, err = finishQueuedInference(ctx, tx, id)
	} else {
		job.CancelRequested = true
	}
	if err != nil {
		return job, err
	}
	return job, tx.Commit()
}

// AutoVisionFinalized checks a committed outcome without exposing its content.
func (s *Store) AutoVisionFinalized(ctx context.Context, id string) (bool, error) {
	var finalized bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_verification_finalizations f JOIN lora_auto_verifications v ON v.id=f.verification_id JOIN gpu_work w ON w.id=f.inference_work_id AND w.user_id=v.user_id AND w.kind='lora_auto_verification' WHERE f.inference_work_id=$1 AND v.state='needs_review')`, id).Scan(&finalized)
	return finalized, err
}

// FinishAutoVisionWithoutResult records a terminal cancelled/failed outcome
// only after the bound inference is settled. It does not release GPU work.
func (s *Store) FinishAutoVisionWithoutResult(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, work, err := lockGPUWork(ctx, tx, id)
	if err != nil {
		return err
	}
	if work.Kind != AutoVerificationGPUKind || work.UserID == nil {
		return ErrGPUWorkConflict
	}
	job, err := scanInference(tx.QueryRowContext(ctx, `SELECT `+inferenceStatusColumns+` FROM gpu_inference_requests WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return err
	}
	if !job.Settled() || job.CompletionCode == "" || job.CompletionCode != work.InferenceCompletion {
		return ErrGPUWorkConflict
	}
	if job.State == "stopped" && job.ExecutorID == "" {
		return ErrGPUWorkConflict
	}
	if job.State == "completed" && !job.CancelRequested && !work.CancellationRequested {
		return ErrGPUWorkConflict
	}
	var verificationID int64
	var state string
	err = tx.QueryRowContext(ctx, `SELECT v.id,v.state FROM lora_auto_verification_inferences b JOIN lora_auto_verifications v ON v.id=b.verification_id AND v.user_id=b.user_id WHERE b.inference_work_id=$1 AND b.user_id=$2 FOR UPDATE OF v`, id, *work.UserID).Scan(&verificationID, &state)
	if err != nil {
		return err
	}
	if work.JobKey != autoVerificationGPUKey(verificationID) {
		return ErrGPUWorkConflict
	}
	if state == "cancelled" || state == "failed" {
		return tx.Commit()
	}
	if state != "running" {
		return ErrAutoVerificationConflict
	}
	outcome := "failed"
	if job.CancelRequested || work.CancellationRequested {
		outcome = "cancelled"
	}
	if _, err = tx.ExecContext(ctx, `UPDATE lora_auto_verifications SET state=$2,result_cipher=''::bytea,revision=revision+1,updated_at=now() WHERE id=$1`, verificationID, outcome); err != nil {
		return err
	}
	return tx.Commit()
}
