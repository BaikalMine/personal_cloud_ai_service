package store

import (
	"context"
	"database/sql"
	"errors"
)

type LoraAutoBudgetSlot struct {
	ModelID, RequestID, BatchID, RequestSHA256, State, Reason string
	ImageCount                                                int
	Allocated                                                 bool
}

// A missing staged migration means the older planner remains in use.
func (s *Store) LoraAutoBudgetScheduleStatus(ctx context.Context, userID int64, jobID string) (bool, bool, error) {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) {
		return false, false, ErrAutoVerificationInvalid
	}
	var table sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT to_regclass('lora_auto_budget_schedule')::text`).Scan(&table); err != nil {
		return false, false, err
	}
	if !table.Valid {
		return false, false, nil
	}
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_budget_schedule s JOIN lora_training_jobs t ON t.id=s.training_job_id AND t.user_id=s.user_id WHERE t.public_id=$1 AND t.user_id=$2)`, jobID, userID).Scan(&exists)
	return true, exists, err
}

func (s *Store) ListLoraAutoBudgetSchedule(ctx context.Context, userID int64, jobID, catalogSHA string, catalogCipher []byte) ([]LoraAutoBudgetSlot, error) {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) || !autoVerificationHash.MatchString(catalogSHA) || len(catalogCipher) == 0 {
		return nil, ErrAutoVerificationInvalid
	}
	available, exists, err := s.LoraAutoBudgetScheduleStatus(ctx, userID, jobID)
	if err != nil || !available || !exists {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT s.model_id,s.request_id,s.batch_id,s.request_sha256,s.image_count,s.allocated,s.state,s.reason FROM lora_auto_budget_schedule s JOIN lora_training_jobs t ON t.id=s.training_job_id AND t.user_id=s.user_id JOIN lora_auto_verification_plans p ON p.training_job_id=t.id AND p.user_id=t.user_id AND p.catalog_sha256=s.catalog_sha256 WHERE t.public_id=$1 AND t.user_id=$2 AND p.catalog_sha256=$3 AND p.catalog_cipher=$4 ORDER BY s.position`, jobID, userID, catalogSHA, catalogCipher)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoraAutoBudgetSlot
	for rows.Next() {
		var p LoraAutoBudgetSlot
		if err := rows.Scan(&p.ModelID, &p.RequestID, &p.BatchID, &p.RequestSHA256, &p.ImageCount, &p.Allocated, &p.State, &p.Reason); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrAutoVerificationConflict
	}
	return out, nil
}

// The caller authenticates the frozen catalog, provides every eligible model
// with an input in catalog order, and derives each digest from its exact values.
// A schedule is accepted only before any input, budget or model plan exists.
func (s *Store) FreezeLoraAutoBudgetSchedule(ctx context.Context, userID int64, jobID, catalogSHA string, catalogCipher []byte, slots []LoraAutoBudgetSlot) ([]LoraAutoBudgetSlot, bool, error) {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) || !autoVerificationHash.MatchString(catalogSHA) || len(catalogCipher) == 0 || len(catalogCipher) > 4<<20 || len(slots) == 0 || len(slots) > 10000 {
		return nil, false, ErrAutoVerificationInvalid
	}
	for i, p := range slots {
		if !validAutoVerificationKey(userID, jobID, p.ModelID) || !autoVerificationID.MatchString(p.RequestID) || !autoVerificationID.MatchString(p.BatchID) || !autoVerificationHash.MatchString(p.RequestSHA256) || p.ImageCount < 1 || p.ImageCount > 20 || (i > 0 && slots[i-1].ModelID >= p.ModelID) {
			return nil, false, ErrAutoVerificationInvalid
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, generationInputReferenceLockID); err != nil {
		return nil, false, err
	}
	var id int64
	var limit int
	var eligible sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT t.id,p.image_limit,p.eligible_count FROM lora_training_jobs t JOIN lora_auto_verification_plans p ON p.training_job_id=t.id AND p.user_id=t.user_id JOIN users u ON u.id=t.user_id WHERE t.public_id=$1 AND t.user_id=$2 AND t.family='flux2-klein' AND t.state='completed' AND NOT t.deletion_pending AND p.catalog_sha256=$3 AND p.catalog_cipher=$4 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings AND u.can_generate_image_to_image)) FOR UPDATE OF p FOR SHARE OF t,u`, jobID, userID, catalogSHA, catalogCipher).Scan(&id, &limit, &eligible)
	if err != nil {
		return nil, false, err
	}
	if !eligible.Valid || int64(len(slots)) > eligible.Int64 {
		return nil, false, ErrAutoVerificationConflict
	}
	rows, err := tx.QueryContext(ctx, `SELECT model_id,request_id,batch_id,request_sha256,image_count,allocated,state,reason FROM lora_auto_budget_schedule WHERE training_job_id=$1 ORDER BY position`, id)
	if err != nil {
		return nil, false, err
	}
	var existing []LoraAutoBudgetSlot
	for rows.Next() {
		var p LoraAutoBudgetSlot
		if err = rows.Scan(&p.ModelID, &p.RequestID, &p.BatchID, &p.RequestSHA256, &p.ImageCount, &p.Allocated, &p.State, &p.Reason); err != nil {
			rows.Close()
			return nil, false, err
		}
		existing = append(existing, p)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, false, err
	}
	rows.Close()
	if len(existing) > 0 {
		if len(existing) != len(slots) {
			return nil, false, ErrAutoVerificationConflict
		}
		for i, p := range existing {
			q := slots[i]
			if p.ModelID != q.ModelID || p.RequestID != q.RequestID || p.BatchID != q.BatchID || p.RequestSHA256 != q.RequestSHA256 || p.ImageCount != q.ImageCount {
				return nil, false, ErrAutoVerificationConflict
			}
		}
		return existing, false, tx.Commit()
	}
	var occupied bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_input_plans WHERE training_job_id=$1 UNION ALL SELECT 1 FROM lora_auto_budget_reservations WHERE training_job_id=$1 UNION ALL SELECT 1 FROM lora_auto_verification_model_plans WHERE training_job_id=$1)`, id).Scan(&occupied); err != nil {
		return nil, false, err
	}
	if occupied {
		return nil, false, ErrAutoVerificationConflict
	}
	out := make([]LoraAutoBudgetSlot, 0, len(slots))
	used := 0
	for i, slot := range slots {
		slot.Allocated = slot.ImageCount <= limit-used
		slot.State, slot.Reason = "budget_exhausted", ""
		if slot.Allocated {
			used += slot.ImageCount
			slot.State = "reserved"
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_budget_schedule(training_job_id,user_id,model_id,model_sha256,catalog_sha256,request_sha256,request_id,batch_id,image_count,position,allocated,state,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, id, userID, slot.ModelID, autoModelHash(slot.ModelID), catalogSHA, slot.RequestSHA256, slot.RequestID, slot.BatchID, slot.ImageCount, i+1, slot.Allocated, slot.State, slot.Reason)
		if err != nil {
			return nil, false, err
		}
		out = append(out, slot)
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return out, true, nil
}

// Only an explicit owner request may reset failed to reserved. Neither action
// is allowed once upload or batch outcome may be uncertain.
func (s *Store) SetLoraAutoBudgetSlotFailure(ctx context.Context, userID int64, jobID, modelID string, retry bool) (bool, error) {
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
	err = tx.QueryRowContext(ctx, `SELECT t.id FROM lora_training_jobs t JOIN lora_auto_verification_plans p ON p.training_job_id=t.id AND p.user_id=t.user_id JOIN users u ON u.id=t.user_id WHERE t.public_id=$1 AND t.user_id=$2 AND t.family='flux2-klein' AND t.state='completed' AND NOT t.deletion_pending AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings AND u.can_generate_image_to_image)) FOR UPDATE OF p FOR SHARE OF t,u`, jobID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrAutoVerificationConflict
	}
	if err != nil {
		return false, err
	}
	var state, requestID, batchID string
	err = tx.QueryRowContext(ctx, `SELECT s.state,s.request_id,s.batch_id FROM lora_auto_budget_schedule s JOIN lora_auto_verification_plans p ON p.training_job_id=s.training_job_id AND p.user_id=s.user_id AND p.catalog_sha256=s.catalog_sha256 WHERE s.training_job_id=$1 AND s.user_id=$2 AND s.model_sha256=$3 AND s.model_id=$4 AND s.allocated FOR UPDATE OF s`, id, userID, autoModelHash(modelID), modelID).Scan(&state, &requestID, &batchID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrAutoVerificationConflict
	}
	if err != nil {
		return false, err
	}
	var unsafe bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND model_sha256=$2 UNION ALL SELECT 1 FROM lora_auto_input_plans i JOIN lora_auto_budget_schedule s ON s.training_job_id=i.training_job_id AND s.model_sha256=i.model_sha256 LEFT JOIN comfy_input_assets a ON a.id=i.input_id AND a.user_id=i.user_id WHERE i.training_job_id=$1 AND i.model_sha256=$2 AND (i.state<>'reserved' OR i.user_id<>s.user_id OR i.model_id<>s.model_id OR i.request_id<>s.request_id OR i.batch_id<>s.batch_id OR i.catalog_sha256<>s.catalog_sha256 OR a.id IS NULL OR a.state<>'reserved' OR NOT a.lora_auto_pin OR a.content_hash<>i.asset_sha256) UNION ALL SELECT 1 FROM lora_auto_budget_reservations b JOIN lora_auto_budget_schedule s ON s.training_job_id=b.training_job_id AND s.model_sha256=b.model_sha256 WHERE b.training_job_id=$1 AND b.model_sha256=$2 AND (b.state<>'reserved' OR b.user_id<>s.user_id OR b.model_id<>s.model_id OR b.catalog_sha256<>s.catalog_sha256 OR b.request_sha256<>s.request_sha256 OR b.request_id<>s.request_id OR b.batch_id<>s.batch_id OR b.image_count<>s.image_count OR NOT EXISTS(SELECT 1 FROM lora_auto_input_plans i WHERE i.training_job_id=b.training_job_id AND i.model_sha256=b.model_sha256 AND i.input_id=b.input_id AND i.state='reserved')) UNION ALL SELECT 1 FROM generation_batches WHERE public_id=$3 OR (user_id=$4 AND request_id=$5))`, id, autoModelHash(modelID), batchID, userID, requestID).Scan(&unsafe)
	if err != nil {
		return false, err
	}
	if unsafe {
		return false, ErrAutoVerificationConflict
	}
	from, to, reason := "reserved", "failed", "input_preparation_failed"
	if retry {
		from, to, reason = "failed", "reserved", ""
	}
	if state == to {
		return false, tx.Commit()
	}
	if state != from {
		return false, ErrAutoVerificationConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE lora_auto_budget_schedule SET state=$3,reason=$4 WHERE training_job_id=$1 AND model_sha256=$2`, id, autoModelHash(modelID), to, reason); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
