package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The gateway must authenticate the encrypted manifest and verify that ImageID
// names the non-excluded AssetID before calling CreateLoraAutoInputPlan.
type LoraAutoInputPlan struct {
	UserID                                                                                   int64
	JobID, ModelID, SnapshotID, SnapshotSHA256, CatalogSHA256, ImageID, AssetID, AssetSHA256 string
	InputID, Filename, Subfolder, RequestID, BatchID, State                                  string
	SizeBytes                                                                                int64
}

const autoInputColumns = `p.user_id,t.public_id,p.model_id,p.snapshot_id,p.snapshot_sha256,p.catalog_sha256,p.image_id,p.asset_id,p.asset_sha256,p.input_id,a.filename,a.subfolder,p.request_id,p.batch_id,p.state,a.size_bytes`

func scanAutoInput(row datasetScanner) (p LoraAutoInputPlan, err error) {
	err = row.Scan(&p.UserID, &p.JobID, &p.ModelID, &p.SnapshotID, &p.SnapshotSHA256, &p.CatalogSHA256, &p.ImageID, &p.AssetID, &p.AssetSHA256, &p.InputID, &p.Filename, &p.Subfolder, &p.RequestID, &p.BatchID, &p.State, &p.SizeBytes)
	return
}

func validAutoInput(p LoraAutoInputPlan) bool {
	if !validAutoVerificationKey(p.UserID, p.JobID, p.ModelID) || !autoVerificationID.MatchString(p.SnapshotID) || !autoVerificationID.MatchString(p.ImageID) || !autoVerificationID.MatchString(p.AssetID) || !autoVerificationHash.MatchString(p.SnapshotSHA256) || !autoVerificationHash.MatchString(p.AssetSHA256) || !autoVerificationID.MatchString(p.RequestID) || !autoVerificationID.MatchString(p.BatchID) || !ValidComfyStorageKey("input:"+p.InputID) || p.SizeBytes <= 0 || p.SizeBytes > 25<<20 {
		return false
	}
	if p.Filename != "gateway-"+p.InputID+".png" && p.Filename != "gateway-"+p.InputID+".jpg" && p.Filename != "gateway-"+p.InputID+".webp" {
		return false
	}
	names, err := canonicalGenerationInputNames([]string{p.Subfolder + "/" + p.Filename})
	return err == nil && len(names) == 1 && p.Subfolder != ""
}

func sameAutoInput(a, b LoraAutoInputPlan) bool {
	a.State, b.State = "", ""
	return a == b
}

// CreateLoraAutoInputPlan reserves quota, persists identity and pins the input
// in one transaction. It never uploads or dispatches generation.
func (s *Store) CreateLoraAutoInputPlan(ctx context.Context, p LoraAutoInputPlan, manifestCipher []byte, catalogSHA string, catalogCipher []byte, quota ComfyInputQuota) (LoraAutoInputPlan, bool, error) {
	if !validAutoInput(p) || len(manifestCipher) == 0 || len(manifestCipher) > 524352 || !autoVerificationHash.MatchString(catalogSHA) || p.CatalogSHA256 != catalogSHA || len(catalogCipher) == 0 || len(catalogCipher) > 4<<20 || quota.UserBytes <= 0 || quota.GlobalBytes <= 0 || quota.UserFiles <= 0 || quota.GlobalFiles <= 0 {
		return LoraAutoInputPlan{}, false, ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return LoraAutoInputPlan{}, false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, generationInputReferenceLockID); err != nil {
		return LoraAutoInputPlan{}, false, err
	}
	var trainingID int64
	err = tx.QueryRowContext(ctx, `SELECT t.id FROM lora_training_jobs t JOIN users u ON u.id=t.user_id
 JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id
 JOIN lora_dataset_snapshots s ON s.id=t.dataset_snapshot_id AND s.user_id=t.user_id AND s.manifest_hash=t.dataset_snapshot_hash
 JOIN lora_dataset_asset_refs r ON r.snapshot_id=s.id AND r.asset_id=$4
 JOIN lora_dataset_assets a ON a.id=r.asset_id AND a.user_id=t.user_id
 WHERE t.public_id=$1 AND t.user_id=$2 AND t.state='completed' AND t.family='flux2-klein' AND NOT t.deletion_pending
 AND s.id=$3 AND s.manifest_hash=$5 AND a.content_hash=$6 AND a.size_bytes=$7 AND s.manifest_cipher=$8
 AND ap.catalog_sha256=$11 AND ap.catalog_cipher=$12
 AND ((a.mime_type='image/png' AND $9='gateway-'||$10||'.png') OR (a.mime_type='image/jpeg' AND $9='gateway-'||$10||'.jpg') OR (a.mime_type='image/webp' AND $9='gateway-'||$10||'.webp'))
 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp())
 AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings AND u.can_generate_image_to_image))
 FOR UPDATE OF ap FOR SHARE OF t,u,s,a,r`, p.JobID, p.UserID, p.SnapshotID, p.AssetID, p.SnapshotSHA256, p.AssetSHA256, p.SizeBytes, manifestCipher, p.Filename, p.InputID, catalogSHA, catalogCipher).Scan(&trainingID)
	if err != nil {
		return LoraAutoInputPlan{}, false, err
	}
	existing, err := scanAutoInput(tx.QueryRowContext(ctx, `SELECT `+autoInputColumns+` FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id JOIN comfy_input_assets a ON a.id=p.input_id WHERE p.training_job_id=$1 AND p.model_sha256=$2 FOR UPDATE OF p`, trainingID, autoModelHash(p.ModelID)))
	if err == nil {
		if !sameAutoInput(existing, p) {
			return LoraAutoInputPlan{}, false, ErrAutoVerificationConflict
		}
		return existing, false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return LoraAutoInputPlan{}, false, err
	}
	if err = reserveComfyInputAsset(ctx, tx, p.UserID, p.InputID, p.Filename, p.Subfolder, p.SizeBytes, p.AssetSHA256, quota); err != nil {
		return LoraAutoInputPlan{}, false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE comfy_input_assets SET lora_auto_pin=true WHERE id=$1`, p.InputID); err != nil {
		return LoraAutoInputPlan{}, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_input_plans(training_job_id,user_id,model_id,model_sha256,snapshot_id,snapshot_sha256,snapshot_cipher,catalog_sha256,catalog_cipher,image_id,asset_id,asset_sha256,input_id,request_id,batch_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, trainingID, p.UserID, p.ModelID, autoModelHash(p.ModelID), p.SnapshotID, p.SnapshotSHA256, manifestCipher, catalogSHA, catalogCipher, p.ImageID, p.AssetID, p.AssetSHA256, p.InputID, p.RequestID, p.BatchID); err != nil {
		return LoraAutoInputPlan{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return LoraAutoInputPlan{}, false, err
	}
	p.State = "reserved"
	return p, true, nil
}

func (s *Store) LoraAutoInputPlan(ctx context.Context, userID int64, jobID, modelID string) (LoraAutoInputPlan, error) {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return LoraAutoInputPlan{}, ErrAutoVerificationInvalid
	}
	return scanAutoInput(s.db.QueryRowContext(ctx, `SELECT `+autoInputColumns+` FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN comfy_input_assets a ON a.id=p.input_id AND a.user_id=p.user_id WHERE p.user_id=$1 AND t.public_id=$2 AND p.model_sha256=$3 AND p.model_id=$4`, userID, jobID, autoModelHash(modelID), modelID))
}

// Cancelled plans are durable tombstones and do not depend on the temporary
// asset surviving retention cleanup. The caller authenticates the catalog.
func (s *Store) ListCancelledLoraAutoInputs(ctx context.Context, userID int64, jobID string) ([]LoraAutoInputPlan, error) {
	if userID <= 0 || !autoVerificationID.MatchString(jobID) {
		return nil, ErrAutoVerificationInvalid
	}
	var inputTable, budgetTable sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT to_regclass('lora_auto_input_plans')::text,to_regclass('lora_auto_budget_reservations')::text`).Scan(&inputTable, &budgetTable); err != nil {
		return nil, err
	}
	if !inputTable.Valid {
		return nil, nil
	}
	if !budgetTable.Valid {
		return nil, ErrAutoVerificationConflict
	}
	rows, err := s.db.QueryContext(ctx, `SELECT p.model_id,p.input_id,p.request_id,p.batch_id,p.catalog_sha256 FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id AND ap.catalog_sha256=p.catalog_sha256 AND ap.catalog_cipher=p.catalog_cipher LEFT JOIN lora_auto_budget_reservations b ON b.training_job_id=p.training_job_id AND b.model_sha256=p.model_sha256 WHERE t.public_id=$1 AND t.user_id=$2 AND t.family='flux2-klein' AND p.state='cancelled' AND p.terminal_reason='cancelled' AND (b.training_job_id IS NULL OR (b.user_id=p.user_id AND b.model_id=p.model_id AND b.input_id=p.input_id AND b.request_id=p.request_id AND b.batch_id=p.batch_id AND b.catalog_sha256=p.catalog_sha256 AND b.state='cancelled'))`, jobID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []LoraAutoInputPlan
	for rows.Next() {
		p := LoraAutoInputPlan{UserID: userID, JobID: jobID, State: "cancelled"}
		if err := rows.Scan(&p.ModelID, &p.InputID, &p.RequestID, &p.BatchID, &p.CatalogSHA256); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

// True grants one upload attempt. False means lookup only, including after a
// crash between this commit and the external request.
func (s *Store) BeginLoraAutoInputUpload(ctx context.Context, userID int64, jobID, modelID string) (bool, error) {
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
	var trainingID int64
	err = tx.QueryRowContext(ctx, `SELECT t.id FROM lora_training_jobs t JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=t.user_id WHERE t.user_id=$1 AND t.public_id=$2 FOR UPDATE OF ap`, userID, jobID).Scan(&trainingID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var scheduleTable sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT to_regclass('lora_auto_budget_schedule')::text`).Scan(&scheduleTable); err != nil {
		return false, err
	}
	if scheduleTable.Valid {
		var hasSchedule bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_budget_schedule WHERE training_job_id=$1)`, trainingID).Scan(&hasSchedule); err != nil {
			return false, err
		}
		if hasSchedule {
			var state string
			err = tx.QueryRowContext(ctx, `SELECT state FROM lora_auto_budget_schedule WHERE training_job_id=$1 AND user_id=$2 AND model_sha256=$3 AND model_id=$4 FOR SHARE`, trainingID, userID, autoModelHash(modelID), modelID).Scan(&state)
			if errors.Is(err, sql.ErrNoRows) {
				return false, ErrAutoVerificationConflict
			}
			if err != nil {
				return false, err
			}
			if state != "reserved" {
				return false, nil
			}
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE lora_auto_input_plans p SET state='unknown',updated_at=now() FROM lora_training_jobs t,users u,lora_dataset_snapshots s,lora_dataset_assets d,lora_dataset_asset_refs r,lora_auto_verification_plans ap,comfy_input_assets a,lora_auto_budget_reservations budget WHERE p.training_job_id=t.id AND p.user_id=t.user_id AND t.user_id=u.id AND p.user_id=$1 AND t.public_id=$2 AND p.model_sha256=$3 AND p.model_id=$4 AND p.state='reserved' AND budget.training_job_id=p.training_job_id AND budget.user_id=p.user_id AND budget.model_sha256=p.model_sha256 AND budget.model_id=p.model_id AND budget.input_id=p.input_id AND budget.request_id=p.request_id AND budget.batch_id=p.batch_id AND budget.catalog_sha256=p.catalog_sha256 AND budget.state='reserved' AND NOT EXISTS(SELECT 1 FROM lora_auto_verification_model_plans m WHERE m.training_job_id=p.training_job_id AND m.model_sha256=p.model_sha256 AND (m.model_id<>p.model_id OR m.request_id<>p.request_id OR m.batch_id<>p.batch_id OR m.plan_sha256<>budget.request_sha256 OR m.image_count<>budget.image_count OR m.state NOT IN ('prepared','unknown','submitted'))) AND t.state='completed' AND NOT t.deletion_pending AND s.id=p.snapshot_id AND s.user_id=p.user_id AND s.manifest_hash=p.snapshot_sha256 AND s.manifest_cipher=p.snapshot_cipher AND t.dataset_snapshot_id=s.id AND t.dataset_snapshot_hash=s.manifest_hash AND d.id=p.asset_id AND d.user_id=p.user_id AND d.content_hash=p.asset_sha256 AND r.snapshot_id=s.id AND r.asset_id=d.id AND ap.training_job_id=t.id AND ap.user_id=p.user_id AND ap.catalog_sha256=p.catalog_sha256 AND ap.catalog_cipher=p.catalog_cipher AND a.id=p.input_id AND a.user_id=p.user_id AND a.state='reserved' AND a.lora_auto_pin AND a.content_hash=p.asset_sha256 AND a.size_bytes=d.size_bytes AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp()) AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings AND u.can_generate_image_to_image))`, userID, jobID, autoModelHash(modelID), modelID)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, tx.Commit()
}

func lockAutoInputSource(ctx context.Context, tx *sql.Tx, p LoraAutoInputPlan) error {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT t.id FROM lora_auto_input_plans p
 JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id
 JOIN users u ON u.id=p.user_id
 JOIN lora_dataset_snapshots s ON s.id=p.snapshot_id AND s.user_id=p.user_id AND s.manifest_hash=p.snapshot_sha256 AND s.manifest_cipher=p.snapshot_cipher AND t.dataset_snapshot_id=s.id AND t.dataset_snapshot_hash=s.manifest_hash
 JOIN lora_dataset_assets d ON d.id=p.asset_id AND d.user_id=p.user_id AND d.content_hash=p.asset_sha256
 JOIN lora_dataset_asset_refs r ON r.snapshot_id=s.id AND r.asset_id=d.id
 JOIN lora_auto_verification_plans ap ON ap.training_job_id=t.id AND ap.user_id=p.user_id AND ap.catalog_sha256=p.catalog_sha256 AND ap.catalog_cipher=p.catalog_cipher
 WHERE p.input_id=$1 AND p.user_id=$2 AND t.public_id=$3 AND p.model_id=$4 AND t.state='completed' AND NOT t.deletion_pending
 AND NOT u.disabled AND (u.account_expires_at IS NULL OR u.account_expires_at>clock_timestamp())
 AND (u.role='admin' OR (u.can_train_image_lora AND u.can_use_quick_generation AND u.can_use_advanced_generation_settings AND u.can_generate_image_to_image))
 FOR SHARE OF t,u,s,d,r,ap`, p.InputID, p.UserID, p.JobID, p.ModelID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAutoVerificationConflict
	}
	return err
}

// Rechecks the current owner, source and permissions immediately before the
// sole upload attempt. It does not change unknown back to a retryable state.
func (s *Store) CheckLoraAutoInputUpload(ctx context.Context, userID int64, jobID, modelID string) error {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := scanAutoInput(tx.QueryRowContext(ctx, `SELECT `+autoInputColumns+` FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN comfy_input_assets a ON a.id=p.input_id AND a.user_id=p.user_id WHERE p.user_id=$1 AND t.public_id=$2 AND p.model_sha256=$3 AND p.model_id=$4 AND ((p.state='unknown' AND a.state='reserved') OR (p.state='stored' AND a.state='stored')) AND a.lora_auto_pin FOR UPDATE OF p,a`, userID, jobID, autoModelHash(modelID), modelID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAutoVerificationConflict
	}
	if err != nil {
		return err
	}
	if err = lockAutoInputSource(ctx, tx, p); err != nil {
		return err
	}
	return tx.Commit()
}

// Confirm only after reading the exact private upstream input and verifying its
// full bytes. A missing or uncertain lookup must not call this method.
func (s *Store) ConfirmLoraAutoInputUpload(ctx context.Context, userID int64, jobID, modelID, inputID, sha256 string, size int64, retention time.Duration) error {
	if !validAutoVerificationKey(userID, jobID, modelID) || !ValidComfyStorageKey("input:"+inputID) || !autoVerificationHash.MatchString(sha256) || size <= 0 || retention < time.Second {
		return ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := scanAutoInput(tx.QueryRowContext(ctx, `SELECT `+autoInputColumns+` FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN comfy_input_assets a ON a.id=p.input_id AND a.user_id=p.user_id WHERE p.user_id=$1 AND t.public_id=$2 AND p.model_sha256=$3 AND p.model_id=$4 FOR UPDATE OF p,a`, userID, jobID, autoModelHash(modelID), modelID))
	if err != nil {
		return err
	}
	if p.InputID != inputID || p.AssetSHA256 != sha256 || p.SizeBytes != size {
		return ErrAutoVerificationConflict
	}
	if p.State == "stored" || p.State == "bound" {
		return tx.Commit()
	}
	if p.State != "unknown" {
		return ErrAutoVerificationConflict
	}
	if err = lockAutoInputSource(ctx, tx, p); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE comfy_input_assets SET state='stored',updated_at=now(),expires_at=now()+($2::bigint*interval '1 second'),cleanup_retry_at=now(),cleanup_attempts=0,cleanup_last_outcome='pending',cleanup_last_attempt_at=NULL WHERE id=$1 AND user_id=$3 AND state='reserved' AND lora_auto_pin`, inputID, int64(retention.Seconds()), userID)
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
	if _, err = tx.ExecContext(ctx, `UPDATE lora_auto_input_plans SET state='stored',updated_at=now() WHERE input_id=$1 AND state='unknown'`, inputID); err != nil {
		return err
	}
	return tx.Commit()
}

// The caller must have re-read and authenticated the entire upstream input.
// A pin alone never renews retention or authorizes a changed input.
func (s *Store) RefreshLoraAutoInputRetention(ctx context.Context, userID int64, jobID, modelID, inputID, sha256 string, size int64, retention time.Duration) error {
	if !validAutoVerificationKey(userID, jobID, modelID) || !ValidComfyStorageKey("input:"+inputID) || !autoVerificationHash.MatchString(sha256) || size <= 0 || retention < time.Second {
		return ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, generationInputReferenceLockID); err != nil {
		return err
	}
	p, err := scanAutoInput(tx.QueryRowContext(ctx, `SELECT `+autoInputColumns+` FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN comfy_input_assets a ON a.id=p.input_id AND a.user_id=p.user_id WHERE p.user_id=$1 AND t.public_id=$2 AND p.model_sha256=$3 AND p.model_id=$4 AND p.state='stored' AND a.state='stored' AND a.lora_auto_pin FOR UPDATE OF p,a`, userID, jobID, autoModelHash(modelID), modelID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAutoVerificationConflict
	}
	if err != nil {
		return err
	}
	if p.InputID != inputID || p.AssetSHA256 != sha256 || p.SizeBytes != size {
		return ErrAutoVerificationConflict
	}
	if err = lockAutoInputSource(ctx, tx, p); err != nil {
		return err
	}
	if err = rejectComfyStorageClaim(ctx, tx, "input:"+inputID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE comfy_input_assets SET expires_at=GREATEST(expires_at,now()+($2::bigint*interval '1 second')),updated_at=now() WHERE id=$1 AND user_id=$3 AND state='stored' AND lora_auto_pin`, inputID, int64(retention.Seconds()), userID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrAutoVerificationConflict
	}
	return tx.Commit()
}

// Bind atomically reconciles the model, consumes its budget and releases the
// pin only after every child of the exact batch has a durable input reference.
func (s *Store) BindLoraAutoInputBatch(ctx context.Context, userID int64, jobID, modelID string) error {
	if !validAutoVerificationKey(userID, jobID, modelID) {
		return ErrAutoVerificationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, generationInputReferenceLockID); err != nil {
		return err
	}
	var settled bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN lora_auto_verification_model_plans m ON m.training_job_id=t.id AND m.model_sha256=p.model_sha256 AND m.model_id=p.model_id AND m.request_id=p.request_id AND m.batch_id=p.batch_id JOIN lora_auto_budget_reservations b ON b.training_job_id=t.id AND b.model_sha256=p.model_sha256 AND b.input_id=p.input_id AND b.request_sha256=m.plan_sha256 AND b.state='consumed' WHERE p.user_id=$1 AND t.public_id=$2 AND p.model_sha256=$3 AND p.model_id=$4 AND p.state='bound' AND m.state='submitted')`, userID, jobID, autoModelHash(modelID), modelID).Scan(&settled)
	if err != nil {
		return err
	}
	if settled {
		return tx.Commit()
	}
	p, err := scanAutoInput(tx.QueryRowContext(ctx, `SELECT `+autoInputColumns+` FROM lora_auto_input_plans p JOIN lora_training_jobs t ON t.id=p.training_job_id AND t.user_id=p.user_id JOIN comfy_input_assets a ON a.id=p.input_id AND a.user_id=p.user_id WHERE p.user_id=$1 AND t.public_id=$2 AND p.model_sha256=$3 AND p.model_id=$4 FOR UPDATE OF p,a`, userID, jobID, autoModelHash(modelID), modelID))
	if err != nil {
		return err
	}
	if p.State == "bound" {
		return ErrAutoVerificationConflict
	}
	if p.State != "stored" {
		return ErrAutoVerificationConflict
	}
	if err = lockAutoInputSource(ctx, tx, p); err != nil {
		return err
	}
	var valid bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM generation_batches b JOIN lora_verifications v ON v.batch_id=b.id JOIN lora_training_jobs t ON t.id=v.training_job_id JOIN lora_auto_verification_model_plans m ON m.training_job_id=t.id AND m.model_id=v.model_id AND m.batch_id=b.public_id AND m.request_id=b.request_id AND m.plan_sha256=v.request_sha256 JOIN lora_auto_budget_reservations budget ON budget.training_job_id=t.id AND budget.user_id=t.user_id AND budget.model_id=v.model_id AND budget.input_id=$8 AND budget.request_id=b.request_id AND budget.batch_id=b.public_id AND budget.request_sha256=v.request_sha256 AND budget.image_count=b.total_count AND budget.state='reserved'
 WHERE b.public_id=$1 AND b.request_id=$2 AND b.user_id=$3 AND b.experiment_mode='lora_verification' AND v.user_id=$3 AND t.user_id=$3 AND t.public_id=$4 AND v.model_id=$5 AND v.dataset_snapshot_id=$6 AND v.dataset_snapshot_hash=$7 AND b.total_count>0 AND b.total_count=m.image_count AND m.state IN ('unknown','submitted')
 AND (SELECT count(*) FROM lora_verification_members vm JOIN generation_jobs g ON g.id=vm.job_id AND g.public_id=vm.job_public_id AND g.batch_id=vm.batch_id JOIN generation_input_references r ON r.job_id=g.id AND r.input_id=$8 WHERE vm.batch_id=b.id AND g.user_id=$3 AND g.input_references_verified AND r.input_name=$9)=b.total_count)`, p.BatchID, p.RequestID, userID, jobID, modelID, p.SnapshotID, p.SnapshotSHA256, p.InputID, fmt.Sprintf("%s/%s", p.Subfolder, p.Filename)).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return ErrAutoVerificationConflict
	}
	budgetUpdate, err := tx.ExecContext(ctx, `UPDATE lora_auto_budget_reservations SET state='consumed',updated_at=now() WHERE input_id=$1 AND user_id=$2 AND state='reserved'`, p.InputID, userID)
	if err != nil {
		return err
	}
	if count, err := budgetUpdate.RowsAffected(); err != nil {
		return err
	} else if count != 1 {
		return ErrAutoVerificationConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE lora_auto_input_plans SET state='bound',updated_at=now() WHERE input_id=$1`, p.InputID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE comfy_input_assets SET lora_auto_pin=false WHERE id=$1 AND lora_auto_pin`, p.InputID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE lora_auto_verification_model_plans m SET state='submitted' FROM lora_training_jobs t,lora_auto_input_plans p,lora_auto_budget_reservations b WHERE m.training_job_id=t.id AND p.training_job_id=t.id AND b.training_job_id=t.id AND p.user_id=t.user_id AND b.user_id=t.user_id AND t.user_id=$1 AND t.public_id=$2 AND m.model_sha256=$3 AND p.model_sha256=m.model_sha256 AND b.model_sha256=m.model_sha256 AND m.model_id=$4 AND p.model_id=m.model_id AND b.model_id=m.model_id AND p.state='bound' AND b.state='consumed' AND b.input_id=p.input_id AND m.request_id=p.request_id AND m.batch_id=p.batch_id AND b.request_id=m.request_id AND b.batch_id=m.batch_id AND b.request_sha256=m.plan_sha256 AND b.image_count=m.image_count AND m.state IN ('unknown','submitted')`, userID, jobID, autoModelHash(modelID), modelID)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil {
		return err
	} else if count != 1 {
		return ErrAutoVerificationConflict
	}
	return tx.Commit()
}
