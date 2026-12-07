package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lib/pq"
)

type AutoVerificationModelPlan struct {
	ModelID, PlanSHA256, RequestID, BatchID, State, Reason string
	PlanCipher                                             []byte
	ImageCount                                             int
	CreatedAt                                              time.Time
}

type AutoVerificationPlanSnapshot struct {
	ImageLimit    int
	PlanCipher    []byte
	PlanSHA256    string
	CatalogCipher []byte
	CatalogSHA256 sql.NullString
	CatalogCount  sql.NullInt64
	EligibleCount sql.NullInt64
}

func (s *Store) AutoVerificationPlanSnapshot(ctx context.Context, userID int64, jobID string) (AutoVerificationPlanSnapshot, error) {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) {
		return AutoVerificationPlanSnapshot{}, ErrAutoVerificationInvalid
	}
	var p AutoVerificationPlanSnapshot
	err := s.db.QueryRowContext(ctx, `SELECT p.image_limit,p.plan_cipher,p.plan_sha256,p.catalog_cipher,p.catalog_sha256,p.catalog_count,(to_jsonb(p)->>'eligible_count')::integer FROM lora_auto_verification_plans p JOIN lora_training_jobs j ON j.id=p.training_job_id AND j.user_id=p.user_id WHERE j.public_id=$1 AND p.user_id=$2`, jobID, userID).Scan(&p.ImageLimit, &p.PlanCipher, &p.PlanSHA256, &p.CatalogCipher, &p.CatalogSHA256, &p.CatalogCount, &p.EligibleCount)
	return p, err
}

// FreezeAutoVerificationCatalogWithEligible atomically freezes the encrypted
// catalog and its authenticated eligible-model count. Requires migration 112.
func (s *Store) FreezeAutoVerificationCatalogWithEligible(ctx context.Context, userID int64, jobID string, cipher []byte, digest string, count, eligible int) (bool, error) {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) || len(cipher) == 0 || len(cipher) > 4<<20 || !autoVerificationHash.MatchString(digest) || count < 0 || count > 10000 || eligible < 0 || eligible > count {
		return false, ErrAutoVerificationInvalid
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `UPDATE lora_auto_verification_plans p SET catalog_cipher=$3,catalog_sha256=$4,catalog_count=$5,eligible_count=$6 FROM lora_training_jobs j WHERE j.id=p.training_job_id AND j.user_id=p.user_id AND j.public_id=$1 AND p.user_id=$2 AND j.state='completed' AND p.catalog_sha256 IS NULL RETURNING j.id`, jobID, userID, cipher, digest, count, eligible).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		snapshot, readErr := s.AutoVerificationPlanSnapshot(ctx, userID, jobID)
		if readErr != nil {
			return false, readErr
		}
		if snapshot.CatalogSHA256.Valid && snapshot.CatalogSHA256.String == digest && snapshot.CatalogCount.Valid && snapshot.CatalogCount.Int64 == int64(count) && snapshot.EligibleCount.Valid && snapshot.EligibleCount.Int64 == int64(eligible) {
			return false, nil
		}
		return false, ErrAutoVerificationConflict
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// SetAutoVerificationEligibleCount initializes a legacy encrypted catalog only
// after the caller authenticates and validates it. It never changes a count.
func (s *Store) SetAutoVerificationEligibleCount(ctx context.Context, userID int64, jobID, digest string, count, eligible int) error {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) || !autoVerificationHash.MatchString(digest) || count < 0 || count > 10000 || eligible < 0 || eligible > count {
		return ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var trainingID int64
	var savedDigest sql.NullString
	var savedCount, savedEligible sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT j.id,p.catalog_sha256,p.catalog_count,p.eligible_count FROM lora_auto_verification_plans p JOIN lora_training_jobs j ON j.id=p.training_job_id AND j.user_id=p.user_id WHERE j.public_id=$1 AND p.user_id=$2 AND j.state='completed' FOR UPDATE OF p`, jobID, userID).Scan(&trainingID, &savedDigest, &savedCount, &savedEligible)
	if err != nil {
		return err
	}
	if !savedDigest.Valid || savedDigest.String != digest || !savedCount.Valid || savedCount.Int64 != int64(count) || savedEligible.Valid && savedEligible.Int64 != int64(eligible) {
		return ErrAutoVerificationConflict
	}
	var existing int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM lora_auto_verification_model_plans WHERE training_job_id=$1`, trainingID).Scan(&existing); err != nil {
		return err
	}
	if existing > eligible {
		return ErrAutoVerificationConflict
	}
	if !savedEligible.Valid {
		if _, err = tx.ExecContext(ctx, `UPDATE lora_auto_verification_plans SET eligible_count=$2 WHERE training_job_id=$1`, trainingID, eligible); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// FreezeAutoVerificationCatalog stores one immutable encrypted model snapshot.
func (s *Store) FreezeAutoVerificationCatalog(ctx context.Context, userID int64, jobID string, cipher []byte, digest string, count int) (bool, error) {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) || len(cipher) == 0 || len(cipher) > 4<<20 || !autoVerificationHash.MatchString(digest) || count < 0 || count > 10000 {
		return false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var trainingID int64
	var existing sql.NullString
	var existingCount sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT j.id,p.catalog_sha256,p.catalog_count FROM lora_auto_verification_plans p JOIN lora_training_jobs j ON j.id=p.training_job_id AND j.user_id=p.user_id WHERE j.public_id=$1 AND p.user_id=$2 AND j.state='completed' FOR UPDATE OF p`, jobID, userID).Scan(&trainingID, &existing, &existingCount)
	if err != nil {
		return false, err
	}
	if existing.Valid {
		if existing.String != digest || !existingCount.Valid || existingCount.Int64 != int64(count) {
			return false, ErrAutoVerificationConflict
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE lora_auto_verification_plans SET catalog_cipher=$1,catalog_sha256=$2,catalog_count=$3 WHERE training_job_id=$4`, cipher, digest, count, trainingID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) AutoVerificationModelPlan(ctx context.Context, userID int64, jobID, modelID string) (AutoVerificationModelPlan, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return AutoVerificationModelPlan{}, ErrAutoVerificationInvalid
	}
	var p AutoVerificationModelPlan
	err := s.db.QueryRowContext(ctx, `SELECT m.model_id,m.plan_sha256,m.request_id,m.batch_id,m.state,m.reason,m.image_count,m.plan_cipher,m.created_at FROM lora_auto_verification_model_plans m JOIN lora_auto_verification_plans p ON p.training_job_id=m.training_job_id JOIN lora_training_jobs j ON j.id=p.training_job_id AND j.user_id=p.user_id WHERE j.public_id=$1 AND p.user_id=$2 AND m.model_sha256=$3`, jobID, userID, autoModelHash(modelID)).Scan(&p.ModelID, &p.PlanSHA256, &p.RequestID, &p.BatchID, &p.State, &p.Reason, &p.ImageCount, &p.PlanCipher, &p.CreatedAt)
	if err == nil && p.ModelID != modelID {
		return AutoVerificationModelPlan{}, ErrAutoVerificationConflict
	}
	return p, err
}

func (s *Store) ListAutoVerificationModelPlans(ctx context.Context, userID int64, jobID string) ([]AutoVerificationModelPlan, error) {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) {
		return nil, ErrAutoVerificationInvalid
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.model_id,m.plan_sha256,m.request_id,m.batch_id,m.state,m.reason,m.image_count,m.plan_cipher,m.created_at FROM lora_auto_verification_model_plans m JOIN lora_auto_verification_plans p ON p.training_job_id=m.training_job_id JOIN lora_training_jobs j ON j.id=p.training_job_id AND j.user_id=p.user_id WHERE j.public_id=$1 AND p.user_id=$2 ORDER BY m.created_at,m.model_sha256`, jobID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plans []AutoVerificationModelPlan
	for rows.Next() {
		var p AutoVerificationModelPlan
		if err := rows.Scan(&p.ModelID, &p.PlanSHA256, &p.RequestID, &p.BatchID, &p.State, &p.Reason, &p.ImageCount, &p.PlanCipher, &p.CreatedAt); err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, rows.Err()
}

// PrepareAutoVerificationModel persists a model snapshot but never dispatches it.
// Replays must reuse both identifiers and the digest of the immutable plan.
func (s *Store) PrepareAutoVerificationModel(ctx context.Context, userID int64, jobID string, p AutoVerificationModelPlan) (AutoVerificationModelPlan, bool, error) {
	if !validAutoVerificationKey(userID, jobID, p.ModelID) || !autoVerificationHash.MatchString(p.PlanSHA256) || !autoVerificationID.MatchString(p.RequestID) || !autoVerificationID.MatchString(p.BatchID) || len(p.PlanCipher) == 0 || len(p.PlanCipher) > 4<<20 || (p.State == "prepared" && (p.ImageCount < 1 || p.ImageCount > 20 || p.Reason != "")) || (p.State == "skipped" && (p.ImageCount != 0 || p.Reason != "reference_unavailable")) || (p.State != "prepared" && p.State != "skipped") {
		return AutoVerificationModelPlan{}, false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutoVerificationModelPlan{}, false, err
	}
	defer tx.Rollback()
	var trainingID int64
	var limit int
	var catalogCount sql.NullInt64
	var family string
	err = tx.QueryRowContext(ctx, `SELECT j.id,j.family,p.image_limit,CASE WHEN to_jsonb(p) ? 'eligible_count' THEN (to_jsonb(p)->>'eligible_count')::integer ELSE p.catalog_count END FROM lora_training_jobs j JOIN lora_auto_verification_plans p ON p.training_job_id=j.id AND p.user_id=j.user_id WHERE j.public_id=$1 AND j.user_id=$2 AND j.state='completed' AND p.catalog_sha256 IS NOT NULL FOR UPDATE OF p`, jobID, userID).Scan(&trainingID, &family, &limit, &catalogCount)
	if err != nil {
		return AutoVerificationModelPlan{}, false, err
	}
	if !catalogCount.Valid {
		return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict
	}
	// There is no verified-reference binding yet, so Flux must not become dispatchable.
	if family == "flux2-klein" && p.State != "skipped" || family != "flux2-klein" && p.State == "skipped" {
		return AutoVerificationModelPlan{}, false, ErrAutoVerificationInvalid
	}
	var existing AutoVerificationModelPlan
	err = tx.QueryRowContext(ctx, `SELECT model_id,plan_sha256,request_id,batch_id,state,reason,image_count,plan_cipher,created_at FROM lora_auto_verification_model_plans WHERE training_job_id=$1 AND model_sha256=$2`, trainingID, autoModelHash(p.ModelID)).Scan(&existing.ModelID, &existing.PlanSHA256, &existing.RequestID, &existing.BatchID, &existing.State, &existing.Reason, &existing.ImageCount, &existing.PlanCipher, &existing.CreatedAt)
	if err == nil {
		if existing.ModelID != p.ModelID || existing.PlanSHA256 != p.PlanSHA256 || existing.RequestID != p.RequestID || existing.BatchID != p.BatchID || (existing.State == "skipped") != (p.State == "skipped") || (existing.State != "budget_exhausted" && existing.Reason != p.Reason) || existing.ImageCount != p.ImageCount {
			return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict
		}
		if err := tx.Commit(); err != nil {
			return AutoVerificationModelPlan{}, false, err
		}
		return existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AutoVerificationModelPlan{}, false, err
	}
	var used, preparedCount int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum(image_count) FILTER (WHERE state IN ('prepared','unknown','submitted')),0),count(*) FROM lora_auto_verification_model_plans WHERE training_job_id=$1`, trainingID).Scan(&used, &preparedCount); err != nil {
		return AutoVerificationModelPlan{}, false, err
	}
	if int64(preparedCount) >= catalogCount.Int64 {
		return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict
	}
	if p.ImageCount > limit-used {
		p.State, p.Reason = "budget_exhausted", "budget_exhausted"
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO lora_auto_verification_model_plans(training_job_id,model_sha256,model_id,plan_cipher,plan_sha256,request_id,batch_id,image_count,state,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING created_at`, trainingID, autoModelHash(p.ModelID), p.ModelID, p.PlanCipher, p.PlanSHA256, p.RequestID, p.BatchID, p.ImageCount, p.State, p.Reason).Scan(&p.CreatedAt)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return AutoVerificationModelPlan{}, false, ErrAutoVerificationConflict
		}
		return AutoVerificationModelPlan{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return AutoVerificationModelPlan{}, false, err
	}
	return p, true, nil
}

// BeginAutoVerificationSubmission records an uncertain outcome before any future
// dispatch. A false result must never be followed by another submission.
func (s *Store) BeginAutoVerificationSubmission(ctx context.Context, userID int64, jobID, modelID string) (bool, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return false, ErrAutoVerificationInvalid
	}
	result, err := s.db.ExecContext(ctx, `UPDATE lora_auto_verification_model_plans m SET state='unknown' FROM lora_training_jobs j, lora_auto_verification_plans p WHERE m.training_job_id=j.id AND p.training_job_id=j.id AND p.user_id=j.user_id AND j.user_id=$1 AND j.public_id=$2 AND j.state='completed' AND j.family<>'flux2-klein' AND m.model_sha256=$3 AND m.model_id=$4 AND m.state='prepared'`, userID, jobID, autoModelHash(modelID), modelID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

// ReconcileAutoVerificationSubmission never creates a batch. It confirms only
// the batch already persisted for this owner, request, source and model.
func (s *Store) ReconcileAutoVerificationSubmission(ctx context.Context, userID int64, jobID, modelID string) (bool, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return false, ErrAutoVerificationInvalid
	}
	result, err := s.db.ExecContext(ctx, `UPDATE lora_auto_verification_model_plans m SET state='submitted' FROM lora_training_jobs j, lora_auto_verification_plans p, generation_batches b, lora_verifications v WHERE m.training_job_id=j.id AND p.training_job_id=j.id AND p.user_id=j.user_id AND j.user_id=$1 AND j.public_id=$2 AND j.family<>'flux2-klein' AND m.model_sha256=$3 AND m.model_id=$4 AND m.state='unknown' AND b.user_id=j.user_id AND b.public_id=m.batch_id AND b.request_id=m.request_id AND b.total_count=m.image_count AND b.experiment_mode='lora_verification' AND v.batch_id=b.id AND v.user_id=j.user_id AND v.training_job_id=j.id AND v.model_id=m.model_id AND v.request_sha256=m.plan_sha256`, userID, jobID, autoModelHash(modelID), modelID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
