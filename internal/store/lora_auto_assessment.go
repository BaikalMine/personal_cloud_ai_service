package store

import (
	"context"
)

type LoraAutoAssessment struct {
	VerificationID, Revision, MediaID int64
	BatchID, GenerationID, WorkID, ResultSHA256, SourceSHA256 string
	ResultCipher []byte
	Sensitive, VisualPending bool
}

// LoraAutoAssessmentForSelection only returns a finalized assessment bound to
// the owner's still-accessible completed LoRA variant. It is not a public view.
func (s *Store) LoraAutoAssessmentForSelection(ctx context.Context, userID int64, trainingID, modelID string) (LoraAutoAssessment, error) {
	if !validAutoVerificationKey(userID, trainingID, modelID) { return LoraAutoAssessment{}, ErrAutoVerificationInvalid }
	var out LoraAutoAssessment
	err := s.db.QueryRowContext(ctx, `SELECT av.id,av.revision,i.media_id,p.batch_id,i.generation_job_id,i.inference_work_id,f.result_sha256,i.media_sha256,av.result_cipher,e.is_sensitive,(m.visual_sensitivity_classified_at IS NULL)
 FROM lora_training_jobs t JOIN users u ON u.id=t.user_id
 JOIN lora_auto_verification_model_plans p ON p.training_job_id=t.id AND p.state='submitted'
 JOIN lora_auto_verifications av ON av.training_job_id=t.id AND av.user_id=t.user_id AND av.model_id=p.model_id AND av.state='needs_review' AND av.progress=100
 JOIN lora_auto_verification_inferences i ON i.verification_id=av.id AND i.user_id=t.user_id AND i.snapshot_id=t.dataset_snapshot_id AND i.snapshot_sha256=t.dataset_snapshot_hash
 JOIN lora_auto_verification_finalizations f ON f.verification_id=av.id AND f.inference_work_id=i.inference_work_id
 JOIN generation_batches b ON b.public_id=p.batch_id AND b.user_id=t.user_id AND b.request_id=p.request_id AND b.experiment_mode='lora_verification' AND b.total_count=p.image_count
 JOIN lora_verifications v ON v.batch_id=b.id AND v.user_id=t.user_id AND v.training_job_id=t.id AND v.model_id=p.model_id AND v.request_sha256=p.plan_sha256 AND v.dataset_snapshot_id=t.dataset_snapshot_id AND v.dataset_snapshot_hash=t.dataset_snapshot_hash
 JOIN lora_verification_members vm ON vm.batch_id=b.id AND vm.variant_index>0
 JOIN generation_jobs g ON g.id=vm.job_id AND g.batch_id=b.id AND g.user_id=t.user_id AND g.public_id=vm.job_public_id AND g.public_id=i.generation_job_id AND g.state='completed'
 JOIN content_events e ON e.user_id=t.user_id AND e.service='comfyui' AND e.kind='comfyui_prompt' AND (e.generation_job_id=g.id OR (e.generation_job_id IS NULL AND g.prompt_id<>'' AND e.external_id=g.prompt_id))
 JOIN content_media m ON m.event_id=e.id AND m.id=i.media_id AND m.media_type='image' AND m.content_hash=i.media_sha256
 WHERE t.user_id=$1 AND t.public_id=$2 AND t.state='completed' AND p.model_id=$3
 AND v.profile_sha256=t.provenance->>'profile_sha256' AND v.artifact_name=t.provenance->'artifact'->>'name' AND v.artifact_sha256=t.provenance->'artifact'->>'sha256' AND v.artifact_bytes=t.artifact_bytes
 AND e.expires_at>clock_timestamp() AND m.expires_at>clock_timestamp() AND m.profile_hidden_at IS NULL
 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings))`, userID, trainingID, modelID).Scan(&out.VerificationID, &out.Revision, &out.MediaID, &out.BatchID, &out.GenerationID, &out.WorkID, &out.ResultSHA256, &out.SourceSHA256, &out.ResultCipher, &out.Sensitive, &out.VisualPending)
	return out, err
}
