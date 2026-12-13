package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"ai-access-gateway/internal/domain"
)

// EnqueueAutoVisionGPUWork is an explicit admission-only entry point. It does
// not make AutoVerificationGPUKind valid for generic enqueue or polling.
func (s *Store) EnqueueAutoVisionGPUWork(ctx context.Context, verificationID, userID int64, workID string, priority bool, queuedAt time.Time) (domain.GPUWork, error) {
	return s.enqueueAutoVisionGPUWork(ctx, verificationID, userID, workID, priority, queuedAt, false)
}

// EnqueueAutoVisionGPUWorkForMiningPause only creates a waiting intention.
func (s *Store) EnqueueAutoVisionGPUWorkForMiningPause(ctx context.Context, verificationID, userID int64, workID string, priority bool, queuedAt time.Time) (domain.GPUWork, error) {
	return s.enqueueAutoVisionGPUWork(ctx, verificationID, userID, workID, priority, queuedAt, true)
}

func (s *Store) enqueueAutoVisionGPUWork(ctx context.Context, verificationID, userID int64, workID string, priority bool, queuedAt time.Time, miningPause bool) (domain.GPUWork, error) {
	if verificationID <= 0 || userID <= 0 || workID == "" || !gpuTextValid(workID, 96) {
		return domain.GPUWork{}, ErrGPUWorkInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.GPUWork{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO gpu_resources(id) VALUES($1) ON CONFLICT(id) DO NOTHING`, domain.GPUPrimaryResource); err != nil {
		return domain.GPUWork{}, err
	}
	if _, err = scanGPUResource(tx.QueryRowContext(ctx, `SELECT `+gpuResourceColumns+` FROM gpu_resources WHERE id=$1 FOR UPDATE`, domain.GPUPrimaryResource)); err != nil {
		return domain.GPUWork{}, err
	}
	var found, batchID int64
	err = tx.QueryRowContext(ctx, `SELECT av.id,b.id FROM lora_auto_verifications av
	 JOIN users u ON u.id=av.user_id
	 JOIN lora_training_jobs t ON t.id=av.training_job_id AND t.user_id=av.user_id
	 JOIN lora_dataset_snapshots s ON s.id=t.dataset_snapshot_id AND s.user_id=av.user_id AND s.manifest_hash=t.dataset_snapshot_hash
	 JOIN lora_auto_verification_model_plans p ON p.training_job_id=t.id AND p.model_sha256=av.model_sha256 AND p.model_id=av.model_id
	 JOIN generation_batches b ON b.public_id=p.batch_id AND b.user_id=av.user_id AND b.request_id=p.request_id
	 JOIN lora_verifications v ON v.batch_id=b.id AND v.user_id=av.user_id AND v.training_job_id=t.id AND v.model_id=av.model_id AND v.request_sha256=p.plan_sha256 AND v.dataset_snapshot_id=s.id AND v.dataset_snapshot_hash=s.manifest_hash
	 WHERE av.id=$1 AND av.user_id=$2 AND av.state='running' AND t.state='completed' AND p.state='submitted' AND p.image_count=2 AND b.total_count=2 AND b.experiment_mode='lora_verification' AND b.cancellation_requested_at IS NULL
	 AND NOT u.disabled AND u.pause_mining_for_quick_generation=$3 AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation))
	 AND (SELECT count(*) FROM lora_verification_members m WHERE m.batch_id=b.id) = 2
	 AND (SELECT count(*) FROM lora_verification_members m JOIN generation_jobs g ON g.id=m.job_id AND g.batch_id=b.id AND g.user_id=av.user_id AND g.public_id=m.job_public_id AND g.state='completed' WHERE m.batch_id=b.id AND m.case_index=0 AND ((m.variant_index=0 AND m.weight='0') OR (m.variant_index=1 AND m.weight='1'))) = 2
	 FOR UPDATE OF av FOR SHARE OF u,t,s,p,b,v`, verificationID, userID, miningPause).Scan(&found, &batchID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.GPUWork{}, ErrGPUWorkConflict
	}
	if err != nil {
		return domain.GPUWork{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.position,m.variant_index,m.weight,m.seed,g.state FROM lora_verification_members m JOIN generation_jobs g ON g.id=m.job_id AND g.batch_id=m.batch_id AND g.user_id=$2 AND g.public_id=m.job_public_id WHERE m.batch_id=$1 ORDER BY m.position FOR SHARE OF m,g`, batchID, userID)
	if err != nil {
		return domain.GPUWork{}, err
	}
	var members int
	var seed int64
	for rows.Next() {
		var position, variant int
		var weight, state string
		var currentSeed int64
		if err = rows.Scan(&position, &variant, &weight, &currentSeed, &state); err != nil {
			rows.Close()
			return domain.GPUWork{}, err
		}
		if members == 0 {
			seed = currentSeed
		}
		if position != members+1 || state != "completed" || currentSeed != seed || (members == 0 && (variant != 0 || weight != "0")) || (members == 1 && (variant != 1 || weight != "1")) || members > 1 {
			rows.Close()
			return domain.GPUWork{}, ErrGPUWorkConflict
		}
		members++
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return domain.GPUWork{}, err
	}
	if members != 2 {
		return domain.GPUWork{}, ErrGPUWorkConflict
	}
	var queued any
	if !queuedAt.IsZero() {
		queued = queuedAt
	}
	key := autoVerificationGPUKey(verificationID)
	inserted, err := tx.ExecContext(ctx, `INSERT INTO gpu_work(id,resource_id,kind,job_key,user_id,priority,queued_at) VALUES($1,$2,$3,$4,$5,$6,LEAST(COALESCE($7::timestamptz,now()),now())) ON CONFLICT(kind,job_key) DO NOTHING`, workID, domain.GPUPrimaryResource, AutoVerificationGPUKind, key, userID, priority, queued)
	if err != nil {
		return domain.GPUWork{}, err
	}
	work, err := scanGPUWork(tx.QueryRowContext(ctx, `SELECT `+gpuWorkColumns+` FROM gpu_work WHERE kind=$1 AND job_key=$2 FOR UPDATE`, AutoVerificationGPUKind, key))
	if err != nil {
		return work, err
	}
	if work.ID != workID || work.ResourceID != domain.GPUPrimaryResource || work.UserID == nil || *work.UserID != userID {
		return work, ErrGPUWorkConflict
	}
	n, err := inserted.RowsAffected()
	if err != nil {
		return work, err
	}
	if n == 1 {
		if err = gpuEvent(ctx, tx, work.ID, work.State, "enqueued", ""); err != nil {
			return work, err
		}
	}
	if work.State == domain.GPUWorkWaiting {
		work, err = scanGPUWork(tx.QueryRowContext(ctx, `UPDATE gpu_work SET ready_until=now()+($2::bigint*interval '1 second'),priority=$3 WHERE id=$1 RETURNING `+gpuWorkColumns, work.ID, int64(domain.GPUIntentLifetime.Seconds()), priority))
		if err != nil {
			return work, err
		}
	}
	return work, tx.Commit()
}
