package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"time"

	"ai-access-gateway/internal/domain"
)

// AutoVerificationGPUKind is deliberately not enabled in GPUWorkKind.Valid.
// The executor must enforce the source and permission fences before rollout.
const AutoVerificationGPUKind domain.GPUWorkKind = "lora_auto_verification"

type AutoVerificationInferenceBinding struct {
	VerificationID int64
	UserID         int64
	WorkID         string
	MetadataCipher []byte
	ReceiptCipher  []byte
	Source         AutoVerificationInferenceSource
}

func autoVerificationGPUKey(id int64) string { return fmt.Sprintf("lora-auto-verification:%d", id) }

func validAutoVerificationInference(input domain.GPUInference, verificationID, userID int64, metadata []byte) bool {
	hash, err := hex.DecodeString(input.RequestHash)
	return verificationID > 0 && userID > 0 && input.ID != "" && err == nil && len(hash) == 32 &&
		len(input.RequestCipher) > 0 && len(input.RequestCipher) <= domain.MaxGPUInferenceRequestBytes+64 &&
		input.TimeoutMS >= 1000 && input.TimeoutMS <= 3600000 && gpuLeaseValid(input.LeaseToken, time.Minute) &&
		len(metadata) > 0 && len(metadata) <= 64<<10
}

// SubmitAutoVerificationGPUInference atomically binds a request to the source
// and transfers the permit. This is dormant: neither migration 106 nor the
// work kind is enabled, and no worker or caller is registered for it. Before
// enabling, the executor must recheck the source, cancellation, and permissions.
func (s *Store) SubmitAutoVerificationGPUInference(ctx context.Context, input domain.GPUInference, verificationID, userID, revision int64, metadata, receipt []byte, source AutoVerificationInferenceSource) (domain.GPUInference, error) {
	if revision < 0 || !validAutoVerificationInference(input, verificationID, userID, metadata) || len(receipt) == 0 || len(receipt) > 64<<10 || !validAutoVerificationSource(source) {
		return domain.GPUInference{}, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.GPUInference{}, err
	}
	defer tx.Rollback()
	resource, work, err := lockGPUWork(ctx, tx, input.ID)
	if err != nil {
		return domain.GPUInference{}, err
	}
	var state string
	var currentRevision int64
	var allowed bool
	err = tx.QueryRowContext(ctx, `SELECT v.state,v.revision,NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) AND (u.role='admin' OR u.can_train_image_lora)
	 FROM lora_auto_verifications v JOIN users u ON u.id=v.user_id JOIN lora_training_jobs j ON j.id=v.training_job_id AND j.user_id=v.user_id
	 WHERE v.id=$1 AND v.user_id=$2 AND j.state='completed' FOR UPDATE OF v`, verificationID, userID).Scan(&state, &currentRevision, &allowed)
	if err != nil {
		return domain.GPUInference{}, err
	}
	if work.Kind != AutoVerificationGPUKind || work.UserID == nil || *work.UserID != userID || work.JobKey != autoVerificationGPUKey(verificationID) || !allowed {
		return domain.GPUInference{}, ErrGPUWorkConflict
	}
	if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, source); err != nil {
		return domain.GPUInference{}, err
	}
	var boundID string
	var savedMetadata, savedReceipt []byte
	err = tx.QueryRowContext(ctx, `SELECT inference_work_id,metadata_cipher,receipt_cipher FROM lora_auto_verification_inferences WHERE verification_id=$1 AND user_id=$2`, verificationID, userID).Scan(&boundID, &savedMetadata, &savedReceipt)
	if err == nil {
		storedSource, sourceErr := readAutoVerificationInferenceSource(ctx, tx, verificationID)
		if sourceErr != nil {
			return domain.GPUInference{}, sourceErr
		}
		if boundID != input.ID || !bytes.Equal(savedMetadata, metadata) || !bytes.Equal(savedReceipt, receipt) || !reflect.DeepEqual(storedSource, source) {
			return domain.GPUInference{}, ErrGPUWorkConflict
		}
		existing, err := scanInference(tx.QueryRowContext(ctx, `SELECT `+inferenceStatusColumns+` FROM gpu_inference_requests WHERE id=$1 FOR UPDATE`, input.ID))
		if err != nil {
			return domain.GPUInference{}, err
		}
		if existing.RequestHash != input.RequestHash || existing.LeaseToken != input.LeaseToken || existing.TimeoutMS != input.TimeoutMS {
			return domain.GPUInference{}, ErrGPUWorkConflict
		}
		return existing, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.GPUInference{}, err
	}
	if state != "running" || currentRevision != revision || work.State != domain.GPUWorkHeld || work.LeaseToken != input.LeaseToken || work.CancellationRequested || work.InferenceCompletion != "" || work.ExternalID != "" || (work.Phase != "reserved" && work.Phase != "resources_ready") {
		return domain.GPUInference{}, ErrGPUWorkConflict
	}
	var id string
	err = tx.QueryRowContext(ctx, `UPDATE gpu_work SET phase='dispatching',external_id=$3,updated_at=now() WHERE id=$1 AND lease_token=$2 AND lease_until>clock_timestamp() RETURNING id`, input.ID, input.LeaseToken, domain.GPUInferenceExternalID(input.ID)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.GPUInference{}, ErrGPUWorkConflict
	}
	if err != nil {
		return domain.GPUInference{}, err
	}
	job, err := scanInference(tx.QueryRowContext(ctx, `INSERT INTO gpu_inference_requests(id,lease_token,request_hash,request_cipher,timeout_ms) VALUES($1,$2,$3,$4,$5) RETURNING `+inferenceStatusColumns, input.ID, input.LeaseToken, input.RequestHash, input.RequestCipher, input.TimeoutMS))
	if err != nil {
		return domain.GPUInference{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_verification_inferences(verification_id,user_id,inference_work_id,metadata_cipher,receipt_cipher,snapshot_id,snapshot_sha256,generation_job_id,media_id,media_sha256) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, verificationID, userID, input.ID, metadata, receipt, source.SnapshotID, source.SnapshotSHA256, source.GenerationJobID, source.MediaID, source.MediaSHA256); err != nil {
		return domain.GPUInference{}, err
	}
	for i, asset := range source.Assets {
		if _, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_verification_inference_assets(verification_id,position,asset_id,asset_sha256) VALUES($1,$2,$3,$4)`, verificationID, i, asset.ID, asset.SHA256); err != nil {
			return domain.GPUInference{}, err
		}
	}
	if err = gpuEvent(ctx, tx, work.ID, work.State, "inference_accepted", domain.GPUInferenceExternalID(work.ID)); err != nil {
		return domain.GPUInference{}, err
	}
	if err = invalidateGPUObservation(ctx, tx, resource.ID); err != nil {
		return domain.GPUInference{}, err
	}
	return job, tx.Commit()
}

// AutoVerificationInference looks up only an owner's bound work; it does not
// expose the inference lease or the encrypted request body.
func (s *Store) AutoVerificationInference(ctx context.Context, userID, verificationID int64) (AutoVerificationInferenceBinding, error) {
	if userID <= 0 || verificationID <= 0 {
		return AutoVerificationInferenceBinding{}, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVerificationInferenceBinding{}, err
	}
	defer tx.Rollback()
	var binding AutoVerificationInferenceBinding
	err = tx.QueryRowContext(ctx, `SELECT b.verification_id,b.user_id,b.inference_work_id,b.metadata_cipher,b.receipt_cipher FROM lora_auto_verification_inferences b
	 JOIN lora_auto_verifications v ON v.id=b.verification_id AND v.user_id=b.user_id
	 JOIN lora_training_jobs j ON j.id=v.training_job_id AND j.user_id=v.user_id
	 JOIN lora_dataset_snapshots s ON s.id=j.dataset_snapshot_id AND s.user_id=v.user_id AND s.manifest_hash=j.dataset_snapshot_hash
	 JOIN gpu_work w ON w.id=b.inference_work_id AND w.user_id=b.user_id AND w.kind='lora_auto_verification' AND w.job_key='lora-auto-verification:'||v.id::text
	 JOIN gpu_inference_requests r ON r.id=w.id
	 JOIN users u ON u.id=b.user_id
	 WHERE b.user_id=$1 AND b.verification_id=$2 AND j.state='completed' AND v.state IN ('running','completed')
	 AND NOT w.cancellation_requested AND NOT r.cancel_requested AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now())
	 AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation))`, userID, verificationID).Scan(&binding.VerificationID, &binding.UserID, &binding.WorkID, &binding.MetadataCipher, &binding.ReceiptCipher)
	if err != nil {
		return binding, err
	}
	binding.Source, err = readAutoVerificationInferenceSource(ctx, tx, verificationID)
	if err != nil {
		return binding, err
	}
	if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, binding.Source); err != nil {
		return binding, err
	}
	return binding, tx.Commit()
}
