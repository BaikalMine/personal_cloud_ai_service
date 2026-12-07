package store

import (
	"context"
	"database/sql"
	"errors"
)

// Callers must authenticate the frozen catalog and derive p.PlanSHA256 from
// its exact model values. Store verifies the same catalog and budget identities.
func (s *Store) PrepareFluxAutoVerificationModel(ctx context.Context, userID int64, jobID string, p AutoVerificationModelPlan, catalogSHA string, catalogCipher []byte) (AutoVerificationModelPlan, bool, error) {
	if !validAutoVerificationKey(userID, jobID, p.ModelID) || !autoVerificationHash.MatchString(p.PlanSHA256) || !autoVerificationHash.MatchString(catalogSHA) || !autoVerificationID.MatchString(p.RequestID) || !autoVerificationID.MatchString(p.BatchID) || len(p.PlanCipher) == 0 || len(p.PlanCipher) > 4<<20 || len(catalogCipher) == 0 || len(catalogCipher) > 4<<20 || p.ImageCount < 1 || p.ImageCount > 20 || p.State != "prepared" || p.Reason != "" {
		return AutoVerificationModelPlan{}, false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { return AutoVerificationModelPlan{}, false, err }
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, generationInputReferenceLockID); err != nil { return AutoVerificationModelPlan{}, false, err }
	var trainingID int64
	var eligible sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT t.id,ap.eligible_count FROM lora_training_jobs t JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id WHERE t.public_id=$1 AND t.user_id=$2 AND t.state='completed' AND t.family='flux2-klein' AND NOT t.deletion_pending AND ap.catalog_sha256=$3 AND ap.catalog_cipher=$4 FOR UPDATE OF ap FOR SHARE OF t`, jobID, userID, catalogSHA, catalogCipher).Scan(&trainingID, &eligible)
	if err != nil { return AutoVerificationModelPlan{}, false, err }
	if !eligible.Valid { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
	var input LoraAutoInputPlan
	var budgetState, budgetDigest, inputState, terminalReason string
	var budgetCount int
	err = tx.QueryRowContext(ctx, `SELECT ip.user_id,t.public_id,ip.model_id,ip.input_id,ip.state,ip.terminal_reason,b.state,b.request_sha256,b.image_count FROM lora_auto_input_plans ip JOIN lora_training_jobs t ON t.id=ip.training_job_id AND t.user_id=ip.user_id JOIN lora_auto_budget_reservations b ON b.training_job_id=ip.training_job_id AND b.user_id=ip.user_id AND b.model_sha256=ip.model_sha256 AND b.model_id=ip.model_id AND b.input_id=ip.input_id AND b.request_id=ip.request_id AND b.batch_id=ip.batch_id AND b.catalog_sha256=ip.catalog_sha256 WHERE ip.training_job_id=$1 AND ip.user_id=$2 AND ip.model_sha256=$3 AND ip.model_id=$4 AND ip.request_id=$5 AND ip.batch_id=$6 AND ip.catalog_sha256=$7 AND ip.catalog_cipher=$8 FOR UPDATE OF ip,b`, trainingID, userID, autoModelHash(p.ModelID), p.ModelID, p.RequestID, p.BatchID, catalogSHA, catalogCipher).Scan(&input.UserID, &input.JobID, &input.ModelID, &input.InputID, &inputState, &terminalReason, &budgetState, &budgetDigest, &budgetCount)
	if errors.Is(err, sql.ErrNoRows) { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
	if err != nil { return AutoVerificationModelPlan{}, false, err }
	if budgetDigest != p.PlanSHA256 || budgetCount != p.ImageCount { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
	if err = lockAutoInputSource(ctx, tx, input); err != nil { return AutoVerificationModelPlan{}, false, err }
	switch budgetState {
	case "reserved":
		if inputState != "stored" { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
		if err = lockFluxPinnedInput(ctx, tx, input.InputID, userID); err != nil { return AutoVerificationModelPlan{}, false, err }
	case "budget_exhausted":
		if inputState != "cancelled" || terminalReason != "budget_exhausted" { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
		p.State, p.Reason = "budget_exhausted", "budget_exhausted"
	case "consumed":
		if inputState != "bound" { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
		p.State = "submitted"
	default:
		return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict
	}
	var existing AutoVerificationModelPlan
	err = tx.QueryRowContext(ctx, `SELECT model_id,plan_sha256,request_id,batch_id,state,reason,image_count,plan_cipher,created_at FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND model_sha256=$2 FOR UPDATE`, trainingID, autoModelHash(p.ModelID)).Scan(&existing.ModelID, &existing.PlanSHA256, &existing.RequestID, &existing.BatchID, &existing.State, &existing.Reason, &existing.ImageCount, &existing.PlanCipher, &existing.CreatedAt)
	if err == nil {
		if existing.ModelID != p.ModelID || existing.PlanSHA256 != p.PlanSHA256 || existing.RequestID != p.RequestID || existing.BatchID != p.BatchID || existing.ImageCount != p.ImageCount || (p.State == "budget_exhausted" && (existing.State != p.State || existing.Reason != p.Reason)) || (p.State == "submitted" && (existing.State != p.State || existing.Reason != "")) || (p.State == "prepared" && ((existing.State != "prepared" && existing.State != "unknown") || existing.Reason != "")) { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
		return existing, false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) { return AutoVerificationModelPlan{}, false, err }
	if p.State == "submitted" { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
	var count int64
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM lora_auto_verification_model_plans WHERE training_job_id=$1`, trainingID).Scan(&count); err != nil { return AutoVerificationModelPlan{}, false, err }
	if count >= eligible.Int64 { return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict }
	err = tx.QueryRowContext(ctx, `INSERT INTO lora_auto_verification_model_plans(training_job_id,model_sha256,model_id,plan_cipher,plan_sha256,request_id,batch_id,image_count,state,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING created_at`, trainingID, autoModelHash(p.ModelID), p.ModelID, p.PlanCipher, p.PlanSHA256, p.RequestID, p.BatchID, p.ImageCount, p.State, p.Reason).Scan(&p.CreatedAt)
	if err != nil { return AutoVerificationModelPlan{}, false, err }
	if err = tx.Commit(); err != nil { return AutoVerificationModelPlan{}, false, err }
	return p, true, nil
}

// The caller holds generationInputReferenceLockID. A pin alone does not
// authorize an expired or claimed input for a new generation batch.
func lockFluxPinnedInput(ctx context.Context, tx *sql.Tx, inputID string, userID int64) error {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT a.id FROM comfy_input_assets a JOIN lora_auto_input_plans p ON p.input_id=a.id AND p.user_id=a.user_id JOIN lora_dataset_assets d ON d.id=p.asset_id AND d.user_id=p.user_id WHERE a.id=$1 AND a.user_id=$2 AND a.state='stored' AND a.lora_auto_pin AND a.expires_at>now() AND a.content_hash=p.asset_sha256 AND a.size_bytes=d.size_bytes FOR UPDATE OF a`, inputID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) { return ErrAutoVerificationConflict }
	if err != nil { return err }
	return rejectComfyStorageClaim(ctx, tx, "input:"+inputID)
}

// A true result permits one submission attempt only. False means lookup only,
// including a prepared plan for which any matching batch already exists.
func (s *Store) BeginFluxAutoVerificationSubmission(ctx context.Context, userID int64, jobID, modelID string) (bool, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) { return false, ErrAutoVerificationInvalid }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { return false, err }
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, generationInputReferenceLockID); err != nil { return false, err }
	var trainingID int64
	err = tx.QueryRowContext(ctx, `SELECT t.id FROM lora_training_jobs t JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id WHERE t.public_id=$1 AND t.user_id=$2 AND t.state='completed' AND t.family='flux2-klein' AND NOT t.deletion_pending AND ap.catalog_sha256 IS NOT NULL FOR UPDATE OF ap FOR SHARE OF t`, jobID, userID).Scan(&trainingID)
	if err != nil { return false, err }
	var input LoraAutoInputPlan
	var state, requestID, batchID string
	err = tx.QueryRowContext(ctx, `SELECT ip.user_id,t.public_id,ip.model_id,ip.input_id,m.state,m.request_id,m.batch_id FROM lora_auto_input_plans ip JOIN lora_training_jobs t ON t.id=ip.training_job_id AND t.user_id=ip.user_id JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id AND ap.catalog_sha256=ip.catalog_sha256 AND ap.catalog_cipher=ip.catalog_cipher JOIN lora_auto_verification_model_plans m ON m.training_job_id=ip.training_job_id AND m.model_sha256=ip.model_sha256 AND m.model_id=ip.model_id AND m.request_id=ip.request_id AND m.batch_id=ip.batch_id JOIN lora_auto_budget_reservations b ON b.training_job_id=ip.training_job_id AND b.user_id=ip.user_id AND b.model_sha256=ip.model_sha256 AND b.model_id=ip.model_id AND b.input_id=ip.input_id AND b.catalog_sha256=ip.catalog_sha256 AND b.request_id=m.request_id AND b.batch_id=m.batch_id AND b.request_sha256=m.plan_sha256 AND b.image_count=m.image_count AND b.state='reserved' WHERE ip.training_job_id=$1 AND ip.user_id=$2 AND ip.model_sha256=$3 AND ip.model_id=$4 AND ip.state='stored' AND m.state IN ('prepared','unknown') AND m.reason='' FOR UPDATE OF ip,m,b`, trainingID, userID, autoModelHash(modelID), modelID).Scan(&input.UserID, &input.JobID, &input.ModelID, &input.InputID, &state, &requestID, &batchID)
	if errors.Is(err, sql.ErrNoRows) { return false, ErrAutoVerificationConflict }
	if err != nil { return false, err }
	if err = lockAutoInputSource(ctx, tx, input); err != nil { return false, err }
	if err = lockFluxPinnedInput(ctx, tx, input.InputID, userID); err != nil { return false, err }
	if state == "unknown" { return false, tx.Commit() }
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM generation_batches WHERE public_id=$1 OR (user_id=$2 AND request_id=$3))`, batchID, userID, requestID).Scan(&exists); err != nil { return false, err }
	result, err := tx.ExecContext(ctx, `UPDATE lora_auto_verification_model_plans SET state='unknown' WHERE training_job_id=$1 AND model_sha256=$2 AND model_id=$3 AND state='prepared'`, trainingID, autoModelHash(modelID), modelID)
	if err != nil { return false, err }
	n, err := result.RowsAffected()
	if err != nil { return false, err }
	if n != 1 { return false, ErrAutoVerificationConflict }
	if err = tx.Commit(); err != nil { return false, err }
	return !exists, nil
}
