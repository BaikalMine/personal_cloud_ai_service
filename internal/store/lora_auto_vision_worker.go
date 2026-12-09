package store

import (
	"context"
	"database/sql"
	"errors"
)

type AutoVisionCandidate struct {
	TrainingID       int64
	UserID           int64
	TrainingPublicID string
	ModelID          string
	ModelSHA256      string
	PlanSHA256       string
}

// AutoVisionSchemaReady requires coordinated, recorded migrations; merely
// creating similarly named tables is not sufficient to enable either worker.
// 125 is provisional and intentionally absent from the real catalog.
func (s *Store) AutoVisionSchemaReady(ctx context.Context) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE (version,name) IN ((104,'lora_auto_verification_progress'),(105,'lora_auto_verification_plans'),(106,'character_dataset_access'),(107,'ordinary_mining_resume_claim'),(125,'lora_auto_verification_inference'),(108,'lora_auto_verification_finalization'))`).Scan(&count)
	return count == 6, err
}

// WithAutoVisionWorker serializes cycles across gateways. A caller must fence
// each invocation by incrementing the source revision before preparing work.
func (s *Store) WithAutoVisionWorker(ctx context.Context, fn func(*sql.Conn) error) (bool, error) {
	return s.withAssistantWorkerLock(ctx, 732190358, fn)
}

func (s *Store) NextAutoVisionCandidate(ctx context.Context, afterTraining int64, afterModel string) (AutoVisionCandidate, error) {
	var candidate AutoVisionCandidate
	err := s.db.QueryRowContext(ctx, `SELECT t.id,t.user_id,t.public_id,p.model_id,p.model_sha256,p.plan_sha256
	 FROM lora_training_jobs t JOIN users u ON u.id=t.user_id
	 JOIN lora_auto_verification_model_plans p ON p.training_job_id=t.id
	 JOIN generation_batches b ON b.public_id=p.batch_id AND b.user_id=t.user_id AND b.request_id=p.request_id
	 JOIN lora_verifications v ON v.batch_id=b.id AND v.user_id=t.user_id AND v.training_job_id=t.id AND v.model_id=p.model_id AND v.request_sha256=p.plan_sha256
	 LEFT JOIN lora_auto_verifications av ON av.training_job_id=t.id AND av.user_id=t.user_id AND av.model_sha256=p.model_sha256
	 WHERE t.state='completed' AND p.state='submitted' AND b.cancellation_requested_at IS NULL
	 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation))
	 AND (av.id IS NULL OR av.state IN ('queued','running'))
	 AND (t.id>$1 OR (t.id=$1 AND p.model_sha256>$2))
	 ORDER BY t.id,p.model_sha256 LIMIT 1`, afterTraining, afterModel).Scan(&candidate.TrainingID, &candidate.UserID, &candidate.TrainingPublicID, &candidate.ModelID, &candidate.ModelSHA256, &candidate.PlanSHA256)
	return candidate, err
}

// NextAutoVisionInference is separate from ordinary inference polling.
func (s *Store) NextAutoVisionInference(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT r.id FROM gpu_inference_requests r JOIN gpu_work w ON w.id=r.id WHERE r.state='queued' AND w.kind='lora_auto_verification' ORDER BY r.created_at,r.id LIMIT 1`).Scan(&id)
	return id, err
}

// FenceAutoVisionRun is a constant-space compare-and-swap fence. A later
// gateway cycle invalidates the earlier revision before it can submit.
func (s *Store) FenceAutoVisionRun(ctx context.Context, userID, verificationID, expectedRevision int64) (int64, error) {
	if userID <= 0 || verificationID <= 0 || expectedRevision < 0 {
		return 0, ErrAutoVerificationInvalid
	}
	var revision int64
	err := s.db.QueryRowContext(ctx, `UPDATE lora_auto_verifications v SET state='running',revision=revision+1,updated_at=now()
	 WHERE v.id=$1 AND v.user_id=$2 AND v.revision=$3 AND v.state IN ('queued','running')
	 AND EXISTS(SELECT 1 FROM users u JOIN lora_training_jobs t ON t.user_id=u.id AND t.id=v.training_job_id WHERE u.id=v.user_id AND t.state='completed' AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>now()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation))) RETURNING v.revision`, verificationID, userID, expectedRevision).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrAutoVerificationConflict
	}
	return revision, err
}
