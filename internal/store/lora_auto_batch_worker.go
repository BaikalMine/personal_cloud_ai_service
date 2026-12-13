package store

import (
	"context"
	"database/sql"
)

type LoraAutoBatchCandidate struct {
	TrainingID       int64
	UserID           int64
	TrainingPublicID string
}

// The supported creation path uses one transaction timestamp for both rows.
// A plan attached after creation is not eligible for this worker.
func (s *Store) NextLoraAutoBatchCandidate(ctx context.Context, after int64) (LoraAutoBatchCandidate, error) {
	if after < 0 {
		return LoraAutoBatchCandidate{}, ErrAutoVerificationInvalid
	}
	var candidate LoraAutoBatchCandidate
	var inputTable, budgetTable sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT to_regclass('lora_auto_input_plans')::text,to_regclass('lora_auto_budget_reservations')::text`).Scan(&inputTable, &budgetTable); err != nil { return candidate, err }
	cancelledCount := `0`
	scheduleCount := `0`
	if inputTable.Valid && budgetTable.Valid {
		cancelledCount = `(SELECT count(*) FROM lora_auto_input_plans i LEFT JOIN lora_auto_budget_reservations b ON b.training_job_id=i.training_job_id AND b.model_sha256=i.model_sha256 WHERE i.training_job_id=t.id AND i.user_id=t.user_id AND i.catalog_sha256=p.catalog_sha256 AND i.catalog_cipher=p.catalog_cipher AND i.state='cancelled' AND i.terminal_reason='cancelled' AND (b.training_job_id IS NULL OR (b.user_id=i.user_id AND b.model_id=i.model_id AND b.input_id=i.input_id AND b.request_id=i.request_id AND b.batch_id=i.batch_id AND b.catalog_sha256=i.catalog_sha256 AND b.state='cancelled')) AND NOT EXISTS(SELECT 1 FROM lora_auto_verification_model_plans m WHERE m.training_job_id=i.training_job_id AND m.model_sha256=i.model_sha256))`
	}
	var scheduleTable sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT to_regclass('lora_auto_budget_schedule')::text`).Scan(&scheduleTable); err != nil { return candidate, err }
	if scheduleTable.Valid && inputTable.Valid && budgetTable.Valid {
		scheduleCount = `(SELECT count(*) FROM lora_auto_budget_schedule s WHERE s.training_job_id=t.id AND s.user_id=t.user_id AND s.catalog_sha256=p.catalog_sha256 AND s.state IN ('failed','budget_exhausted') AND NOT EXISTS(SELECT 1 FROM lora_auto_verification_model_plans m WHERE m.training_job_id=s.training_job_id AND m.model_sha256=s.model_sha256) AND NOT EXISTS(SELECT 1 FROM lora_auto_input_plans i WHERE i.training_job_id=s.training_job_id AND i.model_sha256=s.model_sha256 AND i.state='cancelled' AND i.terminal_reason='cancelled'))`
	}
	err := s.db.QueryRowContext(ctx, `SELECT t.id,t.user_id,t.public_id FROM lora_training_jobs t
 JOIN lora_auto_verification_plans p ON p.training_job_id=t.id AND p.user_id=t.user_id AND p.created_at=t.created_at
 WHERE t.id>$1 AND t.user_id IS NOT NULL AND t.state='completed'
 AND (p.catalog_sha256 IS NULL OR (to_jsonb(p)->>'eligible_count') IS NULL OR (to_jsonb(p)->>'eligible_count')::integer<>((SELECT count(*) FROM lora_auto_verification_model_plans m WHERE m.training_job_id=t.id)+`+cancelledCount+`+`+scheduleCount+`)
 OR EXISTS(SELECT 1 FROM lora_auto_verification_model_plans m WHERE m.training_job_id=t.id AND m.state IN ('prepared','unknown')))
 ORDER BY t.id LIMIT 1`, after).Scan(&candidate.TrainingID, &candidate.UserID, &candidate.TrainingPublicID)
	if err == sql.ErrNoRows {
		return LoraAutoBatchCandidate{}, sql.ErrNoRows
	}
	return candidate, err
}
