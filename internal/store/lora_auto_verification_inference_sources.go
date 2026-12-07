package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
)

type AutoVerificationSourceAsset struct{ ID, SHA256 string }
type AutoVerificationInferenceSource struct {
	SnapshotID, SnapshotSHA256, GenerationJobID string
	TrainingID, BatchID, ModelID, WorkflowID, Family string
	MediaID                                     int64
	MediaSHA256                                 string
	Assets                                      []AutoVerificationSourceAsset
}

func validAutoVerificationSource(source AutoVerificationInferenceSource) bool {
	validHash := func(value string) bool {
		decoded, err := hex.DecodeString(value)
		return err == nil && len(decoded) == 32 && hex.EncodeToString(decoded) == value
	}
	if source.SnapshotID == "" || source.GenerationJobID == "" || source.MediaID <= 0 || !validHash(source.SnapshotSHA256) || !validHash(source.MediaSHA256) || len(source.Assets) < 1 || len(source.Assets) > 4 {
		return false
	}
	seen := map[string]bool{}
	for _, asset := range source.Assets {
		if asset.ID == "" || seen[asset.ID] || !validHash(asset.SHA256) {
			return false
		}
		seen[asset.ID] = true
	}
	return true
}

func readAutoVerificationInferenceSource(ctx context.Context, tx *sql.Tx, verificationID int64) (AutoVerificationInferenceSource, error) {
	var source AutoVerificationInferenceSource
	err := tx.QueryRowContext(ctx, `SELECT i.snapshot_id,i.snapshot_sha256,i.generation_job_id,i.media_id,i.media_sha256,t.public_id,b.public_id,p.model_id,b.workflow_id,t.family FROM lora_auto_verification_inferences i JOIN lora_auto_verifications av ON av.id=i.verification_id AND av.user_id=i.user_id JOIN lora_training_jobs t ON t.id=av.training_job_id AND t.user_id=av.user_id JOIN lora_auto_verification_model_plans p ON p.training_job_id=t.id AND p.model_sha256=av.model_sha256 AND p.model_id=av.model_id JOIN generation_batches b ON b.public_id=p.batch_id AND b.user_id=av.user_id AND b.request_id=p.request_id WHERE i.verification_id=$1`, verificationID).Scan(&source.SnapshotID, &source.SnapshotSHA256, &source.GenerationJobID, &source.MediaID, &source.MediaSHA256, &source.TrainingID, &source.BatchID, &source.ModelID, &source.WorkflowID, &source.Family)
	if err != nil {
		return source, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT asset_id,asset_sha256 FROM lora_auto_verification_inference_assets WHERE verification_id=$1 ORDER BY position`, verificationID)
	if err != nil {
		return source, err
	}
	defer rows.Close()
	for rows.Next() {
		var asset AutoVerificationSourceAsset
		if err = rows.Scan(&asset.ID, &asset.SHA256); err != nil {
			return source, err
		}
		source.Assets = append(source.Assets, asset)
	}
	if err = rows.Err(); err != nil {
		return source, err
	}
	if !validAutoVerificationSource(source) {
		return source, ErrGPUWorkConflict
	}
	return source, nil
}

// Locks every mutable source through the transaction. An authenticated gateway
// receipt is still required to prove manifest inclusion and transformation.
func checkAutoVerificationInferenceSource(ctx context.Context, tx *sql.Tx, verificationID, userID int64, source AutoVerificationInferenceSource) error {
	if !validAutoVerificationSource(source) {
		return ErrGPUWorkInput
	}
	var found int64
	var role, family, workflow, model, trainingID, batchID string
	err := tx.QueryRowContext(ctx, `SELECT av.id,u.role,t.family,b.workflow_id,p.model_id,t.public_id,b.public_id FROM lora_auto_verifications av
	 JOIN users u ON u.id=av.user_id
	 JOIN lora_training_jobs t ON t.id=av.training_job_id AND t.user_id=av.user_id
	 JOIN lora_dataset_snapshots s ON s.id=t.dataset_snapshot_id AND s.user_id=av.user_id AND s.manifest_hash=t.dataset_snapshot_hash
	 JOIN lora_auto_verification_model_plans p ON p.training_job_id=t.id AND p.model_sha256=av.model_sha256 AND p.model_id=av.model_id
	 JOIN generation_batches b ON b.public_id=p.batch_id AND b.user_id=av.user_id AND b.request_id=p.request_id AND b.experiment_mode='lora_verification'
	 JOIN lora_verifications v ON v.batch_id=b.id AND v.user_id=av.user_id AND v.training_job_id=t.id AND v.model_id=av.model_id AND v.request_sha256=p.plan_sha256 AND v.dataset_snapshot_id=s.id AND v.dataset_snapshot_hash=s.manifest_hash
	 JOIN lora_verification_members vm ON vm.batch_id=b.id AND vm.variant_index>0
	 JOIN generation_jobs g ON g.id=vm.job_id AND g.batch_id=b.id AND g.user_id=av.user_id AND g.public_id=vm.job_public_id
	 JOIN content_events e ON e.user_id=av.user_id AND (e.generation_job_id=g.id OR (e.generation_job_id IS NULL AND g.prompt_id<>'' AND e.external_id=g.prompt_id)) AND e.service='comfyui' AND e.kind='comfyui_prompt'
	 JOIN content_media m ON m.event_id=e.id
	 WHERE av.id=$1 AND av.user_id=$2 AND av.state='running' AND t.state='completed' AND p.state='submitted' AND b.cancellation_requested_at IS NULL
	 AND s.id=$3 AND s.manifest_hash=$4 AND g.public_id=$5 AND g.state='completed' AND m.id=$6 AND m.media_type='image' AND m.content_hash=$7
	 AND m.expires_at>now() AND e.expires_at>now() AND m.profile_hidden_at IS NULL
	 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings AND ((t.family='krea2' AND u.can_generate_text_to_image) OR (t.family='flux2-klein' AND u.can_generate_image_to_image))))
	 FOR SHARE OF av,u,t,s,p,b,v,vm,g,e,m`, verificationID, userID, source.SnapshotID, source.SnapshotSHA256, source.GenerationJobID, source.MediaID, source.MediaSHA256).Scan(&found, &role, &family, &workflow, &model, &trainingID, &batchID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGPUWorkConflict
	}
	if err != nil {
		return err
	}
	if source.ModelID != "" && (source.ModelID != model || source.WorkflowID != workflow || source.Family != family || source.TrainingID != trainingID || source.BatchID != batchID) { return ErrGPUWorkConflict }
	if err = checkAutoVisionGenerationPolicy(ctx, tx, userID, role, family, workflow, model); err != nil {
		return err
	}
	for _, asset := range source.Assets {
		var id string
		err = tx.QueryRowContext(ctx, `SELECT a.id FROM lora_dataset_assets a JOIN lora_dataset_asset_refs r ON r.asset_id=a.id WHERE a.id=$1 AND a.user_id=$2 AND a.content_hash=$3 AND r.snapshot_id=$4 FOR SHARE OF a,r`, asset.ID, userID, asset.SHA256, source.SnapshotID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrGPUWorkConflict
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// CheckAutoVisionSource is an early fence before GPU admission. Submission and
// executor claim repeat the same check transactionally; this is not a permit.
func (s *Store) CheckAutoVisionSource(ctx context.Context, verificationID, userID int64, source AutoVerificationInferenceSource) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	if err = checkAutoVerificationInferenceSource(ctx, tx, verificationID, userID, source); err != nil { return err }
	return tx.Commit()
}
