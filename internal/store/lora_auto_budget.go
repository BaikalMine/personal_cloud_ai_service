package store

import (
	"context"
	"database/sql"
	"errors"
)

type LoraAutoBudgetReservation struct {
	UserID                                                                           int64
	JobID, ModelID, InputID, RequestID, BatchID, CatalogSHA256, RequestSHA256, State string
	ImageCount                                                                       int
}

// LoraAutoExhaustedBudget reads the durable terminal decision even after the
// unpinned temporary input asset has been removed by retention cleanup.
func (s *Store) LoraAutoExhaustedBudget(ctx context.Context, userID int64, jobID, modelID string) (LoraAutoBudgetReservation, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return LoraAutoBudgetReservation{}, ErrAutoVerificationInvalid
	}
	var b LoraAutoBudgetReservation
	err := s.db.QueryRowContext(ctx, `SELECT b.user_id,b.model_id,b.input_id,b.request_id,b.batch_id,b.catalog_sha256,b.request_sha256,b.image_count,b.state
 FROM lora_auto_budget_reservations b
 JOIN lora_auto_input_plans p ON p.training_job_id=b.training_job_id AND p.user_id=b.user_id AND p.model_sha256=b.model_sha256 AND p.model_id=b.model_id AND p.input_id=b.input_id AND p.request_id=b.request_id AND p.batch_id=b.batch_id AND p.catalog_sha256=b.catalog_sha256
 JOIN lora_training_jobs t ON t.id=b.training_job_id AND t.user_id=b.user_id
 JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id AND ap.catalog_sha256=b.catalog_sha256
 JOIN users u ON u.id=b.user_id
 WHERE t.public_id=$1 AND b.user_id=$2 AND b.model_sha256=$3 AND b.model_id=$4 AND t.family='flux2-klein' AND t.state='completed' AND NOT t.deletion_pending AND b.state='budget_exhausted' AND p.state='cancelled' AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings AND u.can_generate_image_to_image))`, jobID, userID, autoModelHash(modelID), modelID).Scan(&b.UserID, &b.ModelID, &b.InputID, &b.RequestID, &b.BatchID, &b.CatalogSHA256, &b.RequestSHA256, &b.ImageCount, &b.State)
	if err != nil {
		return LoraAutoBudgetReservation{}, err
	}
	b.JobID = jobID
	return b, nil
}

// Reservation is scoped to an authenticated frozen input plan. The gateway
// must authenticate the catalog and compute requestSHA from its frozen values.
func (s *Store) ReserveLoraAutoBudget(ctx context.Context, userID int64, jobID, modelID, requestSHA string, imageCount int) (LoraAutoBudgetReservation, bool, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) || !autoVerificationHash.MatchString(requestSHA) || imageCount < 1 || imageCount > 20 {
		return LoraAutoBudgetReservation{}, false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, generationInputReferenceLockID); err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	var trainingID int64
	var limit int
	var eligible sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT t.id,ap.image_limit,ap.eligible_count FROM lora_training_jobs t JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id WHERE t.user_id=$1 AND t.public_id=$2 AND t.state='completed' AND t.family='flux2-klein' AND NOT t.deletion_pending FOR UPDATE OF ap FOR SHARE OF t`, userID, jobID).Scan(&trainingID, &limit, &eligible)
	if err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	if !eligible.Valid {
		return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
	}
	// Once a schedule exists it is authoritative, including on reservation
	// replay. An older deployment without migration 119 keeps its legacy path.
	var scheduleTable sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT to_regclass('lora_auto_budget_schedule')::text`).Scan(&scheduleTable); err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	scheduledState, scheduledRequest, scheduledBatch, scheduledCatalog := "", "", "", ""
	if scheduleTable.Valid {
		var hasSchedule bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_budget_schedule WHERE training_job_id=$1)`, trainingID).Scan(&hasSchedule); err != nil {
			return LoraAutoBudgetReservation{}, false, err
		}
		if hasSchedule {
			var expectedSHA string
			var expectedCount int
			err = tx.QueryRowContext(ctx, `SELECT s.state,s.request_sha256,s.image_count,s.request_id,s.batch_id,s.catalog_sha256 FROM lora_auto_budget_schedule s JOIN lora_auto_verification_plans p ON p.training_job_id=s.training_job_id AND p.user_id=s.user_id AND p.catalog_sha256=s.catalog_sha256 WHERE s.training_job_id=$1 AND s.user_id=$2 AND s.model_sha256=$3 AND s.model_id=$4 FOR SHARE OF s`, trainingID, userID, autoModelHash(modelID), modelID).Scan(&scheduledState, &expectedSHA, &expectedCount, &scheduledRequest, &scheduledBatch, &scheduledCatalog)
			if errors.Is(err, sql.ErrNoRows) {
				return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
			}
			if err != nil {
				return LoraAutoBudgetReservation{}, false, err
			}
			if expectedSHA != requestSHA || expectedCount != imageCount || (scheduledState != "reserved" && scheduledState != "budget_exhausted") {
				return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
			}
		}
	}
	var saved LoraAutoBudgetReservation
	err = tx.QueryRowContext(ctx, `SELECT b.user_id,b.model_id,b.input_id,b.request_id,b.batch_id,b.catalog_sha256,b.request_sha256,b.image_count,b.state FROM lora_auto_budget_reservations b JOIN lora_auto_input_plans p ON p.training_job_id=b.training_job_id AND p.user_id=b.user_id AND p.model_sha256=b.model_sha256 AND p.model_id=b.model_id AND p.input_id=b.input_id AND p.request_id=b.request_id AND p.batch_id=b.batch_id AND p.catalog_sha256=b.catalog_sha256 JOIN users u ON u.id=b.user_id WHERE b.training_job_id=$1 AND b.user_id=$2 AND b.model_sha256=$3 AND b.model_id=$4 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings AND u.can_generate_image_to_image)) FOR UPDATE OF b,p FOR SHARE OF u`, trainingID, userID, autoModelHash(modelID), modelID).Scan(&saved.UserID, &saved.ModelID, &saved.InputID, &saved.RequestID, &saved.BatchID, &saved.CatalogSHA256, &saved.RequestSHA256, &saved.ImageCount, &saved.State)
	if err == nil {
		if saved.RequestSHA256 != requestSHA || saved.ImageCount != imageCount {
			return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
		}
		if scheduledState != "" && (scheduledState == "budget_exhausted") != (saved.State == "budget_exhausted") {
			return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
		}
		if scheduledState != "" && (saved.RequestID != scheduledRequest || saved.BatchID != scheduledBatch || saved.CatalogSHA256 != scheduledCatalog) {
			return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
		}
		saved.JobID = jobID
		return saved, false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return LoraAutoBudgetReservation{}, false, err
	}
	p, err := scanAutoInput(tx.QueryRowContext(ctx, `SELECT `+autoInputColumns+` FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN comfy_input_assets a ON a.id=p.input_id AND a.user_id=p.user_id WHERE p.training_job_id=$1 AND p.user_id=$2 AND p.model_sha256=$3 AND p.model_id=$4 FOR UPDATE OF p,a`, trainingID, userID, autoModelHash(modelID), modelID))
	if err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	if err = lockAutoInputSource(ctx, tx, p); err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	result := LoraAutoBudgetReservation{UserID: userID, JobID: jobID, ModelID: modelID, InputID: p.InputID, RequestID: p.RequestID, BatchID: p.BatchID, CatalogSHA256: p.CatalogSHA256, RequestSHA256: requestSHA, ImageCount: imageCount}
	if p.State != "reserved" {
		return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
	}
	if scheduledState != "" && (p.RequestID != scheduledRequest || p.BatchID != scheduledBatch || p.CatalogSHA256 != scheduledCatalog) {
		return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
	}
	var used, count int
	err = tx.QueryRowContext(ctx, `SELECT
 (SELECT COALESCE(sum(image_count),0) FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND state IN ('prepared','unknown','submitted')) +
 (SELECT COALESCE(sum(b.image_count),0) FROM lora_auto_budget_reservations b WHERE b.training_job_id=$1 AND b.state IN ('reserved','consumed') AND NOT EXISTS(SELECT 1 FROM lora_auto_verification_model_plans m WHERE m.training_job_id=b.training_job_id AND m.model_sha256=b.model_sha256 AND m.model_id=b.model_id AND m.request_id=b.request_id AND m.batch_id=b.batch_id AND m.plan_sha256=b.request_sha256 AND m.image_count=b.image_count AND m.state IN ('prepared','unknown','submitted'))),
 (SELECT count(*) FROM lora_auto_verification_model_plans WHERE training_job_id=$1) + (SELECT count(*) FROM lora_auto_budget_reservations b WHERE b.training_job_id=$1 AND NOT EXISTS(SELECT 1 FROM lora_auto_verification_model_plans m WHERE m.training_job_id=b.training_job_id AND m.model_sha256=b.model_sha256 AND m.model_id=b.model_id AND m.request_id=b.request_id AND m.batch_id=b.batch_id AND m.plan_sha256=b.request_sha256 AND m.image_count=b.image_count))`, trainingID).Scan(&used, &count)
	if err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	var prior bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND model_sha256=$2)`, trainingID, autoModelHash(modelID)).Scan(&prior); err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	if prior || int64(count) >= eligible.Int64 {
		return LoraAutoBudgetReservation{}, false, ErrAutoVerificationConflict
	}
	result.State = "reserved"
	if scheduledState == "budget_exhausted" || scheduledState == "" && imageCount > limit-used {
		result.State = "budget_exhausted"
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_budget_reservations(training_job_id,user_id,model_id,model_sha256,catalog_sha256,request_sha256,request_id,batch_id,input_id,image_count,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, trainingID, userID, modelID, autoModelHash(modelID), p.CatalogSHA256, requestSHA, p.RequestID, p.BatchID, p.InputID, imageCount, result.State)
	if err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	if result.State == "budget_exhausted" {
		if err = cancelAutoInputBeforeUpload(ctx, tx, p, "budget_exhausted"); err != nil {
			return LoraAutoBudgetReservation{}, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return LoraAutoBudgetReservation{}, false, err
	}
	return result, true, nil
}

// Caller holds the reference lock and row locks. Never releases an unknown or
// stored input, because an external upload may already have happened.
func cancelAutoInputBeforeUpload(ctx context.Context, tx *sql.Tx, p LoraAutoInputPlan, reason string) error {
	if p.State != "reserved" || (reason != "cancelled" && reason != "budget_exhausted") {
		return ErrAutoVerificationConflict
	}
	result, err := tx.ExecContext(ctx, `UPDATE lora_auto_input_plans SET state='cancelled',terminal_reason=$2,updated_at=now() WHERE input_id=$1 AND state='reserved'`, p.InputID, reason)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrAutoVerificationConflict
	}
	result, err = tx.ExecContext(ctx, `UPDATE comfy_input_assets SET lora_auto_pin=false,expires_at=clock_timestamp(),cleanup_retry_at=clock_timestamp(),updated_at=now() WHERE id=$1 AND user_id=$2 AND state='reserved' AND lora_auto_pin`, p.InputID, p.UserID)
	if err != nil {
		return err
	}
	n, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrAutoVerificationConflict
	}
	return nil
}

// Cancellation is safe only before the upload attempt's unknown marker.
func (s *Store) CancelLoraAutoBudget(ctx context.Context, userID int64, jobID, modelID string) (bool, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, generationInputReferenceLockID); err != nil {
		return false, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT t.id FROM lora_training_jobs t JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id WHERE t.user_id=$1 AND t.public_id=$2 FOR UPDATE OF ap FOR SHARE OF t`, userID, jobID).Scan(&id)
	if err != nil {
		return false, err
	}
	var inputState string
	err = tx.QueryRowContext(ctx, `SELECT state FROM lora_auto_input_plans WHERE training_job_id=$1 AND user_id=$2 AND model_sha256=$3 AND model_id=$4 FOR UPDATE`, id, userID, autoModelHash(modelID), modelID).Scan(&inputState)
	if err != nil {
		return false, err
	}
	if inputState == "cancelled" {
		return false, tx.Commit()
	}
	if inputState != "reserved" {
		return false, ErrAutoVerificationConflict
	}
	var modelState string
	err = tx.QueryRowContext(ctx, `SELECT state FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND model_sha256=$2 FOR UPDATE`, id, autoModelHash(modelID)).Scan(&modelState)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if modelState == "unknown" || modelState == "submitted" {
		return false, ErrAutoVerificationConflict
	}
	var state string
	err = tx.QueryRowContext(ctx, `SELECT state FROM lora_auto_budget_reservations WHERE training_job_id=$1 AND user_id=$2 AND model_sha256=$3 AND model_id=$4 FOR UPDATE`, id, userID, autoModelHash(modelID), modelID).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if state != "" && state != "reserved" {
		return false, ErrAutoVerificationConflict
	}
	p, err := scanAutoInput(tx.QueryRowContext(ctx, `SELECT `+autoInputColumns+` FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN comfy_input_assets a ON a.id=p.input_id AND a.user_id=p.user_id WHERE p.training_job_id=$1 AND p.user_id=$2 AND p.model_sha256=$3 AND p.model_id=$4 FOR UPDATE OF p,a`, id, userID, autoModelHash(modelID), modelID))
	if err != nil {
		return false, err
	}
	if err = lockAutoInputSource(ctx, tx, p); err != nil {
		return false, err
	}
	if state == "reserved" {
		if _, err = tx.ExecContext(ctx, `UPDATE lora_auto_budget_reservations SET state='cancelled',updated_at=now() WHERE training_job_id=$1 AND model_sha256=$2 AND state='reserved'`, id, autoModelHash(modelID)); err != nil {
			return false, err
		}
	}
	if err = cancelAutoInputBeforeUpload(ctx, tx, p, "cancelled"); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
