package store

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"

	"ai-access-gateway/internal/domain"
)

type AutoVerificationFinalization struct {
	VerificationID int64
	WorkID         string
	ResultCipher   []byte
	ResultSHA256   string
}

func autoFinalizationHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// FinalizeAutoVerification commits an assessment only while the original GPU
// lease and the same terminal encrypted response are still held. The gateway
// must authenticate and parse that response before calling this method.
func (s *Store) FinalizeAutoVerification(ctx context.Context, userID, verificationID int64, workID, lease, responseSHA, resultSHA string, resultCipher []byte) (bool, error) {
	if userID <= 0 || verificationID <= 0 || workID == "" || !gpuLeaseValid(lease, domain.GPUMaxLeaseDuration) || !autoVerificationHash.MatchString(responseSHA) || !autoVerificationHash.MatchString(resultSHA) || len(resultCipher) == 0 || len(resultCipher) > 4<<20 {
		return false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	_, work, err := lockGPUWork(ctx, tx, workID)
	if err != nil {
		return false, err
	}
	var state string
	var owner int64
	err = tx.QueryRowContext(ctx, `SELECT v.state,v.user_id FROM lora_auto_verifications v JOIN users u ON u.id=v.user_id WHERE v.id=$1 AND v.user_id=$2 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation)) FOR UPDATE OF v FOR SHARE OF u`, verificationID, userID).Scan(&state, &owner)
	if err != nil {
		return false, err
	}
	if work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != userID || work.JobKey != autoVerificationGPUKey(verificationID) {
		return false, ErrAutoVerificationConflict
	}
	var savedWork, savedResponse, savedResult, savedLease string
	err = tx.QueryRowContext(ctx, `SELECT inference_work_id,response_sha256,result_sha256,lease_sha256 FROM lora_auto_verification_finalizations WHERE verification_id=$1`, verificationID).Scan(&savedWork, &savedResponse, &savedResult, &savedLease)
	if err == nil {
		if state != "needs_review" || savedWork != workID || savedResponse != responseSHA || savedResult != resultSHA || subtle.ConstantTimeCompare([]byte(savedLease), []byte(autoFinalizationHash([]byte(lease)))) != 1 {
			return false, ErrAutoVerificationConflict
		}
		return false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if state != "running" || work.State != domain.GPUWorkHeld || work.LeaseToken != lease || work.CancellationRequested || work.LeaseUntil == nil {
		return false, ErrAutoVerificationConflict
	}
	var live bool
	if err = tx.QueryRowContext(ctx, `SELECT $1::timestamptz>clock_timestamp()`, work.LeaseUntil).Scan(&live); err != nil {
		return false, err
	}
	if !live {
		return false, ErrAutoVerificationConflict
	}
	var boundID string
	if err = tx.QueryRowContext(ctx, `SELECT inference_work_id FROM lora_auto_verification_inferences WHERE verification_id=$1 AND user_id=$2`, verificationID, userID).Scan(&boundID); err != nil {
		return false, err
	}
	if boundID != workID {
		return false, ErrAutoVerificationConflict
	}
	source, err := readAutoVerificationInferenceSource(ctx, tx, verificationID)
	if err != nil {
		return false, err
	}
	if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, source); err != nil {
		return false, err
	}
	job, err := scanInference(tx.QueryRowContext(ctx, `SELECT `+inferenceStatusColumns+` FROM gpu_inference_requests WHERE id=$1 FOR UPDATE`, workID))
	if err != nil {
		return false, err
	}
	if job.State != "completed" || job.CompletionCode != "executor_terminal" || job.CancelRequested || job.LeaseToken != lease || job.ResponseStatus < 200 || job.ResponseStatus >= 300 || len(job.ResponseCipher) == 0 || autoFinalizationHash(job.ResponseCipher) != responseSHA || job.ResultExpiresAt == nil {
		return false, ErrAutoVerificationConflict
	}
	if err = tx.QueryRowContext(ctx, `SELECT $1::timestamptz>clock_timestamp()`, job.ResultExpiresAt).Scan(&live); err != nil {
		return false, err
	}
	if !live {
		return false, ErrAutoVerificationConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE lora_auto_verifications SET state='needs_review',progress=100,result_cipher=$2,revision=revision+1,updated_at=now() WHERE id=$1`, verificationID, resultCipher); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_verification_finalizations(verification_id,inference_work_id,response_sha256,result_sha256,lease_sha256) VALUES($1,$2,$3,$4,$5)`, verificationID, workID, responseSHA, resultSHA, autoFinalizationHash([]byte(lease))); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// ReadAutoVerificationFinalization is owner- and lease-token scoped, including
// after a successful release. It does not expose the stored lease hash.
func (s *Store) ReadAutoVerificationFinalization(ctx context.Context, userID, verificationID int64, workID, lease string) (AutoVerificationFinalization, error) {
	if userID <= 0 || verificationID <= 0 || workID == "" || lease == "" {
		return AutoVerificationFinalization{}, ErrAutoVerificationInvalid
	}
	var result AutoVerificationFinalization
	var leaseHash string
	err := s.db.QueryRowContext(ctx, `SELECT v.id,f.inference_work_id,v.result_cipher,f.result_sha256,f.lease_sha256 FROM lora_auto_verifications v JOIN lora_auto_verification_finalizations f ON f.verification_id=v.id JOIN users u ON u.id=v.user_id JOIN gpu_work w ON w.id=f.inference_work_id AND w.user_id=v.user_id WHERE v.id=$1 AND v.user_id=$2 AND f.inference_work_id=$3 AND v.state='needs_review' AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation))`, verificationID, userID, workID).Scan(&result.VerificationID, &result.WorkID, &result.ResultCipher, &result.ResultSHA256, &leaseHash)
	if err != nil {
		return AutoVerificationFinalization{}, err
	}
	if subtle.ConstantTimeCompare([]byte(leaseHash), []byte(autoFinalizationHash([]byte(lease)))) != 1 {
		return AutoVerificationFinalization{}, ErrAutoVerificationConflict
	}
	return result, nil
}
