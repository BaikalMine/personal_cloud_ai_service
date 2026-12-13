package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
)

type LoraPrivateReview struct {
	TrainingJobID, UserID, PreviewMediaID, PreviewRevision int64
	VerificationID, ResultRevision                         int64
	ModelID, BatchID, GenerationID, SourceSHA256           string
	InferenceWorkID, ResultSHA256                          string
	SourceMediaID                                          int64
	PreviewCipher                                          []byte
	PreviewMIME                                            string
	PreviewSize                                            int64
	Sensitive, VisualPending                               bool
	ResultCipher                                           []byte
	Approved                                               bool
}

const loraPrivateReviewFrom = ` FROM lora_private_previews p
 JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id AND t.state='completed'
 JOIN users u ON u.id=p.user_id
 JOIN content_events e ON e.id=p.event_id AND e.user_id=p.user_id AND e.service='lora_preview' AND e.kind='lora_preview'
 JOIN content_media m ON m.id=p.media_id AND m.event_id=e.id AND m.content_hash=p.source_sha256 AND m.media_type='image'
 JOIN lora_auto_verification_model_plans ap ON ap.training_job_id=t.id AND ap.model_id=p.source_model_id AND ap.batch_id=p.source_batch_public_id AND ap.state='submitted'
 JOIN lora_auto_verifications v ON v.training_job_id=t.id AND v.user_id=p.user_id AND v.model_id=p.source_model_id AND v.state='needs_review' AND v.progress=100
 JOIN lora_auto_verification_inferences i ON i.verification_id=v.id AND i.user_id=p.user_id AND i.generation_job_id=p.source_generation_public_id AND i.media_sha256=p.source_sha256
 JOIN lora_auto_verification_finalizations f ON f.verification_id=v.id AND f.inference_work_id=i.inference_work_id
 WHERE p.user_id=$1 AND t.public_id=$2 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp())
 AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation))`

const loraPrivateReviewColumns = `p.training_job_id,p.user_id,p.media_id,p.revision,v.id,v.revision,p.source_model_id,p.source_batch_public_id,p.source_generation_public_id,p.source_sha256,i.inference_work_id,f.result_sha256,v.result_cipher,i.media_id,m.payload_cipher,m.mime_type,m.size_bytes,e.is_sensitive,(m.visual_sensitivity_classified_at IS NULL)`

func scanLoraPrivateReview(row interface{ Scan(...any) error }, withApproval bool) (LoraPrivateReview, error) {
	var result LoraPrivateReview
	var previewApprovalHash, resultApprovalHash string
	args := []any{&result.TrainingJobID, &result.UserID, &result.PreviewMediaID, &result.PreviewRevision, &result.VerificationID, &result.ResultRevision, &result.ModelID, &result.BatchID, &result.GenerationID, &result.SourceSHA256, &result.InferenceWorkID, &result.ResultSHA256, &result.ResultCipher, &result.SourceMediaID, &result.PreviewCipher, &result.PreviewMIME, &result.PreviewSize, &result.Sensitive, &result.VisualPending}
	if withApproval {
		args = append(args, &previewApprovalHash, &resultApprovalHash)
	}
	err := row.Scan(args...)
	if err == nil && withApproval {
		result.Approved = previewApprovalHash != "" && previewApprovalHash == privateReviewHash(result.PreviewCipher) && resultApprovalHash == privateReviewHash(result.ResultCipher)
	}
	return result, err
}

func privateReviewHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// LoraPrivateReview reads only a finalized result whose inference source is the
// same image as the owner's durable preview. It does not expose a lease token.
func (s *Store) LoraPrivateReview(ctx context.Context, userID int64, trainingID string) (LoraPrivateReview, error) {
	if userID <= 0 || !autoVerificationID.MatchString(trainingID) {
		return LoraPrivateReview{}, ErrAutoVerificationInvalid
	}
	return scanLoraPrivateReview(s.db.QueryRowContext(ctx, `SELECT `+loraPrivateReviewColumns+`, COALESCE((SELECT a.preview_cipher_sha256 FROM lora_private_approvals a WHERE a.training_job_id=p.training_job_id AND a.user_id=p.user_id AND a.preview_media_id=p.media_id AND a.preview_revision=p.revision AND a.verification_id=v.id AND a.result_revision=v.revision AND a.result_sha256=f.result_sha256 AND a.preview_sensitive=e.is_sensitive AND a.preview_visual_pending=(m.visual_sensitivity_classified_at IS NULL)),''), COALESCE((SELECT a.result_cipher_sha256 FROM lora_private_approvals a WHERE a.training_job_id=p.training_job_id AND a.user_id=p.user_id AND a.preview_media_id=p.media_id AND a.preview_revision=p.revision AND a.verification_id=v.id AND a.result_revision=v.revision AND a.result_sha256=f.result_sha256 AND a.preview_sensitive=e.is_sensitive AND a.preview_visual_pending=(m.visual_sensitivity_classified_at IS NULL)),'')`+loraPrivateReviewFrom, userID, trainingID), true)
}

func sameLoraPrivateReviewSnapshot(a, b LoraPrivateReview) bool {
	return a.TrainingJobID == b.TrainingJobID && a.UserID == b.UserID && a.PreviewMediaID == b.PreviewMediaID && a.PreviewRevision == b.PreviewRevision && a.VerificationID == b.VerificationID && a.ResultRevision == b.ResultRevision && a.ResultSHA256 == b.ResultSHA256 && a.SourceMediaID == b.SourceMediaID && a.InferenceWorkID == b.InferenceWorkID && a.GenerationID == b.GenerationID && a.ModelID == b.ModelID && a.BatchID == b.BatchID && a.SourceSHA256 == b.SourceSHA256 && a.PreviewMIME == b.PreviewMIME && a.PreviewSize == b.PreviewSize && a.Sensitive == b.Sensitive && a.VisualPending == b.VisualPending && bytes.Equal(a.PreviewCipher, b.PreviewCipher) && bytes.Equal(a.ResultCipher, b.ResultCipher)
}

// UpdateLoraPrivateReviewDescription binds the encrypted draft to the same
// authenticated review snapshot used by the caller, under the approval locks.
func (s *Store) UpdateLoraPrivateReviewDescription(ctx context.Context, userID int64, trainingID string, expected LoraPrivateReview, cipher []byte) (int64, error) {
	if userID <= 0 || !autoVerificationID.MatchString(trainingID) || expected.UserID != userID || len(cipher) == 0 || len(cipher) > 65536 {
		return 0, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	current, err := scanLoraPrivateReview(tx.QueryRowContext(ctx, `SELECT `+loraPrivateReviewColumns+loraPrivateReviewFrom+` FOR UPDATE OF p,v FOR SHARE OF t,u,e,m,ap,i,f`, userID, trainingID), false)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrAutoVerificationConflict
	}
	if err != nil {
		return 0, err
	}
	if !sameLoraPrivateReviewSnapshot(current, expected) {
		return 0, ErrAutoVerificationConflict
	}
	var revision int64
	if err = tx.QueryRowContext(ctx, `UPDATE lora_private_previews SET description_cipher=$2,revision=revision+1,updated_at=now() WHERE training_job_id=$1 RETURNING revision`, current.TrainingJobID, cipher).Scan(&revision); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return revision, nil
}

// ApproveLoraPrivateReview writes only a private review decision; it has no
// publication side effect and rejects any changed preview or result snapshot.
func (s *Store) ApproveLoraPrivateReview(ctx context.Context, userID int64, trainingID string, expected LoraPrivateReview) error {
	if userID <= 0 || !autoVerificationID.MatchString(trainingID) || expected.UserID != userID || expected.PreviewMediaID <= 0 || expected.PreviewRevision < 0 || expected.VerificationID <= 0 || expected.ResultRevision < 0 || !autoVerificationHash.MatchString(expected.ResultSHA256) || len(expected.ResultCipher) == 0 {
		return ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := scanLoraPrivateReview(tx.QueryRowContext(ctx, `SELECT `+loraPrivateReviewColumns+loraPrivateReviewFrom+` FOR UPDATE OF p,v FOR SHARE OF t,u,e,m,ap,i,f`, userID, trainingID), false)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAutoVerificationConflict
	}
	if err != nil {
		return err
	}
	if !sameLoraPrivateReviewSnapshot(current, expected) {
		return ErrAutoVerificationConflict
	}
	if current.Sensitive || current.VisualPending {
		return ErrAutoVerificationConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO lora_private_approvals(training_job_id,user_id,preview_media_id,preview_revision,verification_id,result_revision,result_sha256,preview_cipher_sha256,result_cipher_sha256,preview_sensitive,preview_visual_pending) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
 ON CONFLICT(training_job_id) DO UPDATE SET user_id=EXCLUDED.user_id,preview_media_id=EXCLUDED.preview_media_id,preview_revision=EXCLUDED.preview_revision,verification_id=EXCLUDED.verification_id,result_revision=EXCLUDED.result_revision,result_sha256=EXCLUDED.result_sha256,preview_cipher_sha256=EXCLUDED.preview_cipher_sha256,result_cipher_sha256=EXCLUDED.result_cipher_sha256,preview_sensitive=EXCLUDED.preview_sensitive,preview_visual_pending=EXCLUDED.preview_visual_pending,approved_at=CASE WHEN lora_private_approvals.preview_media_id=EXCLUDED.preview_media_id AND lora_private_approvals.preview_revision=EXCLUDED.preview_revision AND lora_private_approvals.verification_id=EXCLUDED.verification_id AND lora_private_approvals.result_revision=EXCLUDED.result_revision AND lora_private_approvals.result_sha256=EXCLUDED.result_sha256 AND lora_private_approvals.preview_cipher_sha256=EXCLUDED.preview_cipher_sha256 AND lora_private_approvals.result_cipher_sha256=EXCLUDED.result_cipher_sha256 AND lora_private_approvals.preview_sensitive=EXCLUDED.preview_sensitive AND lora_private_approvals.preview_visual_pending=EXCLUDED.preview_visual_pending THEN lora_private_approvals.approved_at ELSE now() END`, current.TrainingJobID, userID, current.PreviewMediaID, current.PreviewRevision, current.VerificationID, current.ResultRevision, current.ResultSHA256, privateReviewHash(current.PreviewCipher), privateReviewHash(current.ResultCipher), current.Sensitive, current.VisualPending)
	if err != nil {
		return err
	}
	return tx.Commit()
}
