package store

import (
	"context"
	"database/sql"
	"errors"

	"ai-access-gateway/internal/domain"
)

const MaxLoraPrivatePreviewBytes = 8 << 20

type LoraPrivatePreviewInput struct {
	UserID                                     int64
	TrainingID, ModelID, BatchID, GenerationID string
	SourceMediaID                              int64
	SourceSHA256                               string
	SizeBytes                                  int64
	MediaCipher, EmptyCipher                   []byte
	Assessment                                 *LoraPrivatePreviewAssessment
}

type LoraPrivatePreviewAssessment struct {
	VerificationID, Revision        int64
	WorkID, ResultSHA256            string
	ResultCipher, DescriptionCipher []byte
}

type LoraPrivatePreview struct {
	Media             domain.ContentMediaRow
	DescriptionCipher []byte
	Revision          int64
	Sensitive         bool
	VisualPending     bool
	SourceSHA256      string
}

func validLoraPrivatePreviewInput(p LoraPrivatePreviewInput) bool {
	return p.UserID > 0 && validAutoVerificationKey(p.UserID, p.TrainingID, p.ModelID) && autoVerificationID.MatchString(p.BatchID) && autoVerificationID.MatchString(p.GenerationID) && p.SourceMediaID > 0 && autoVerificationHash.MatchString(p.SourceSHA256) && p.SizeBytes > 0 && p.SizeBytes <= MaxLoraPrivatePreviewBytes && len(p.MediaCipher) > 0 && len(p.MediaCipher) <= MaxLoraPrivatePreviewBytes+1024 && len(p.EmptyCipher) > 0 && len(p.EmptyCipher) <= 1024
}

// CreateLoraPrivatePreview never publishes the copy. Source ownership, batch
// identity and live output are locked and rechecked in the same transaction.
// The gateway must hash plaintext before encrypting and must never log it.
func (s *Store) CreateLoraPrivatePreview(ctx context.Context, p LoraPrivatePreviewInput) (int64, bool, error) {
	if !validLoraPrivatePreviewInput(p) {
		return 0, false, ErrAutoVerificationInvalid
	}
	if p.Assessment != nil && (p.Assessment.VerificationID <= 0 || p.Assessment.Revision < 0 || p.Assessment.WorkID == "" || !autoVerificationHash.MatchString(p.Assessment.ResultSHA256) || len(p.Assessment.ResultCipher) == 0 || len(p.Assessment.ResultCipher) > 4<<20 || len(p.Assessment.DescriptionCipher) == 0 || len(p.Assessment.DescriptionCipher) > 65536) {
		return 0, false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	var trainingID, sourceEventID int64
	var mime string
	proofJoins, proofWhere, proofLocks := "", "", ""
	args := []any{p.UserID, p.TrainingID, p.ModelID, p.BatchID, p.GenerationID, p.SourceMediaID, p.SourceSHA256, p.SizeBytes}
	if p.Assessment != nil {
		proofJoins = ` JOIN lora_auto_verifications av ON av.training_job_id=t.id AND av.user_id=t.user_id AND av.model_id=ap.model_id
 JOIN lora_auto_verification_inferences i ON i.verification_id=av.id AND i.user_id=t.user_id AND i.snapshot_id=t.dataset_snapshot_id AND i.snapshot_sha256=t.dataset_snapshot_hash
 JOIN lora_auto_verification_finalizations f ON f.verification_id=av.id AND f.inference_work_id=i.inference_work_id `
		proofWhere = ` AND av.id=$9 AND av.revision=$10 AND av.state='needs_review' AND av.progress=100 AND av.result_cipher=$11 AND f.result_sha256=$12 AND i.inference_work_id=$13 AND i.generation_job_id=g.public_id AND i.media_id=m.id AND i.media_sha256=m.content_hash AND v.dataset_snapshot_id=t.dataset_snapshot_id AND v.dataset_snapshot_hash=t.dataset_snapshot_hash AND NOT e.is_sensitive AND m.visual_sensitivity_classified_at IS NOT NULL `
		proofLocks = ` FOR SHARE OF av,i,f `
		args = append(args, p.Assessment.VerificationID, p.Assessment.Revision, p.Assessment.ResultCipher, p.Assessment.ResultSHA256, p.Assessment.WorkID)
	}
	err = tx.QueryRowContext(ctx, `SELECT t.id,e.id,m.mime_type
 FROM lora_training_jobs t JOIN users u ON u.id=t.user_id
 JOIN lora_auto_verification_model_plans ap ON ap.training_job_id=t.id
 JOIN generation_batches b ON b.user_id=t.user_id AND b.public_id=ap.batch_id AND b.request_id=ap.request_id AND b.experiment_mode='lora_verification' AND b.total_count=ap.image_count
 JOIN lora_verifications v ON v.batch_id=b.id AND v.user_id=t.user_id AND v.training_job_id=t.id AND v.training_public_id=t.public_id AND v.model_id=ap.model_id AND v.request_sha256=ap.plan_sha256
 JOIN lora_verification_members vm ON vm.batch_id=b.id AND vm.variant_index>0
 JOIN generation_jobs g ON g.id=vm.job_id AND g.batch_id=b.id AND g.user_id=t.user_id AND g.public_id=vm.job_public_id AND g.state='completed'
 JOIN content_events e ON e.user_id=t.user_id AND e.service='comfyui' AND e.kind='comfyui_prompt' AND (e.generation_job_id=g.id OR (e.generation_job_id IS NULL AND g.prompt_id<>'' AND e.external_id=g.prompt_id))
 JOIN content_media m ON m.event_id=e.id `+proofJoins+`
 WHERE t.user_id=$1 AND t.public_id=$2 AND t.state='completed' AND ap.model_id=$3 AND ap.batch_id=$4 AND ap.state='submitted'
 AND g.public_id=$5 AND m.id=$6 AND m.content_hash=$7 AND m.size_bytes=$8 AND m.media_type='image' AND m.mime_type IN ('image/png','image/jpeg','image/webp')
 AND e.expires_at>clock_timestamp() AND m.expires_at>clock_timestamp() AND m.profile_hidden_at IS NULL
 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp())
 AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings))
 AND v.profile_sha256=t.provenance->>'profile_sha256' AND v.artifact_name=t.provenance->'artifact'->>'name'
 AND v.artifact_sha256=t.provenance->'artifact'->>'sha256' AND v.artifact_bytes=t.artifact_bytes AND v.artifact_name=t.artifact_name
 `+proofWhere+` FOR UPDATE OF t FOR SHARE OF u,ap,b,v,vm,g,e,m `+proofLocks, args...).Scan(&trainingID, &sourceEventID, &mime)
	if err != nil {
		return 0, false, err
	}
	var mediaID int64
	var model, batch, generation, hash string
	err = tx.QueryRowContext(ctx, `SELECT media_id,source_model_id,source_batch_public_id,source_generation_public_id,source_sha256 FROM lora_private_previews WHERE training_job_id=$1 AND user_id=$2 FOR UPDATE`, trainingID, p.UserID).Scan(&mediaID, &model, &batch, &generation, &hash)
	if err == nil {
		if model != p.ModelID || batch != p.BatchID || generation != p.GenerationID || hash != p.SourceSHA256 {
			return 0, false, ErrAutoVerificationConflict
		}
		if err := tx.Commit(); err != nil {
			return 0, false, err
		}
		return mediaID, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	var eventID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO content_events(user_id,service,kind,model,prompt_cipher,response_cipher,metadata_cipher,expires_at,is_sensitive,sensitivity_classified_at,username_snapshot)
 SELECT $1,'lora_preview','lora_preview','',$2,$2,$2,'9999-12-31 00:00:00+00'::timestamptz,e.is_sensitive,e.sensitivity_classified_at,u.username
 FROM content_events e JOIN users u ON u.id=$1 WHERE e.id=$3 RETURNING id`, p.UserID, p.EmptyCipher, sourceEventID).Scan(&eventID)
	if err != nil {
		return 0, false, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO content_media(event_id,media_type,mime_type,original_name,subfolder,storage_type,payload_cipher,size_bytes,content_hash,expires_at,storage_format,visual_sensitivity_classified_at)
 SELECT $1,'image',$2,'lora-preview','','',$3,$4,$5,'9999-12-31 00:00:00+00'::timestamptz,'inline_v1',m.visual_sensitivity_classified_at FROM content_media m WHERE m.id=$6 RETURNING id`, eventID, mime, p.MediaCipher, p.SizeBytes, p.SourceSHA256, p.SourceMediaID).Scan(&mediaID)
	if err != nil {
		return 0, false, err
	}
	var description []byte
	if p.Assessment != nil {
		description = p.Assessment.DescriptionCipher
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO lora_private_previews(training_job_id,user_id,event_id,media_id,source_batch_public_id,source_generation_public_id,source_model_id,source_sha256,description_cipher) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, trainingID, p.UserID, eventID, mediaID, p.BatchID, p.GenerationID, p.ModelID, p.SourceSHA256, nonNilBytes(description))
	if err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return mediaID, true, nil
}

func (s *Store) LoraPrivatePreview(ctx context.Context, userID int64, trainingID string) (LoraPrivatePreview, error) {
	if userID <= 0 || !autoVerificationID.MatchString(trainingID) {
		return LoraPrivatePreview{}, ErrAutoVerificationInvalid
	}
	var p LoraPrivatePreview
	err := s.db.QueryRowContext(ctx, `SELECT m.id,m.media_type,m.mime_type,m.original_name,m.payload_cipher,m.size_bytes,m.storage_format,p.description_cipher,p.revision,e.is_sensitive,(m.visual_sensitivity_classified_at IS NULL),p.source_sha256
 FROM lora_private_previews p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id
 JOIN content_events e ON e.id=p.event_id AND e.user_id=p.user_id AND e.service='lora_preview' AND e.kind='lora_preview'
 JOIN content_media m ON m.id=p.media_id AND m.event_id=e.id
 JOIN users u ON u.id=p.user_id
 WHERE p.user_id=$1 AND t.public_id=$2 AND t.state='completed' AND m.media_type='image' AND m.storage_format='inline_v1' AND m.content_hash=p.source_sha256 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND (u.role='admin' OR u.can_train_image_lora)`, userID, trainingID).Scan(&p.Media.ID, &p.Media.MediaType, &p.Media.MIMEType, &p.Media.OriginalName, &p.Media.PayloadCipher, &p.Media.SizeBytes, &p.Media.StorageFormat, &p.DescriptionCipher, &p.Revision, &p.Sensitive, &p.VisualPending, &p.SourceSHA256)
	return p, err
}

func (s *Store) UpdateLoraPrivateDescription(ctx context.Context, userID int64, trainingID string, revision int64, cipher []byte) (int64, error) {
	if userID <= 0 || !autoVerificationID.MatchString(trainingID) || revision < 0 || len(cipher) == 0 || len(cipher) > 65536 {
		return 0, ErrAutoVerificationInvalid
	}
	var next int64
	err := s.db.QueryRowContext(ctx, `UPDATE lora_private_previews p SET description_cipher=$4,revision=p.revision+1,updated_at=now() FROM lora_training_jobs t,users u
 WHERE t.id=p.training_job_id AND t.user_id=p.user_id AND t.state='completed' AND u.id=p.user_id AND p.user_id=$1 AND t.public_id=$2 AND p.revision=$3
 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND (u.role='admin' OR u.can_train_image_lora) RETURNING p.revision`, userID, trainingID, revision, cipher).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrAutoVerificationConflict
	}
	return next, err
}

func (s *Store) DeleteLoraPrivatePreview(ctx context.Context, userID int64, trainingID string) (bool, error) {
	if userID <= 0 || !autoVerificationID.MatchString(trainingID) {
		return false, ErrAutoVerificationInvalid
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM lora_private_previews p USING lora_training_jobs t WHERE p.training_job_id=t.id AND p.user_id=t.user_id AND p.user_id=$1 AND t.public_id=$2`, userID, trainingID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
