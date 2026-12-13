package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

type AutoVisionItemSpec struct {
	ID              string `json:"id"`
	Position        int    `json:"position"`
	GenerationJobID string `json:"generation_job_id"`
	MediaID         int64  `json:"media_id"`
	MediaSHA256     string `json:"media_sha256"`
}

type AutoVisionSetSpec struct {
	VerificationID int64                         `json:"verification_id"`
	UserID         int64                         `json:"user_id"`
	BatchPublicID  string                        `json:"batch_public_id"`
	SnapshotID     string                        `json:"snapshot_id"`
	SnapshotSHA256 string                        `json:"snapshot_sha256"`
	Assets         []AutoVerificationSourceAsset `json:"assets"`
	Items          []AutoVisionItemSpec          `json:"items"`
}

func validAutoVisionSet(spec AutoVisionSetSpec) bool {
	if spec.UserID <= 0 || spec.VerificationID <= 0 || spec.BatchPublicID == "" || len(spec.Items) < 1 || len(spec.Items) > 16 {
		return false
	}
	seenID, seenPosition, seenJob, seenMedia := map[string]bool{}, map[int]bool{}, map[string]bool{}, map[int64]bool{}
	last := 0
	for _, item := range spec.Items {
		source := AutoVerificationInferenceSource{SnapshotID: spec.SnapshotID, SnapshotSHA256: spec.SnapshotSHA256, GenerationJobID: item.GenerationJobID, MediaID: item.MediaID, MediaSHA256: item.MediaSHA256, Assets: spec.Assets}
		if !autoVerificationID.MatchString(item.ID) || item.Position <= last || item.Position > 20 || seenID[item.ID] || seenPosition[item.Position] || seenJob[item.GenerationJobID] || seenMedia[item.MediaID] || !validAutoVerificationSource(source) {
			return false
		}
		last = item.Position
		seenID[item.ID], seenPosition[item.Position], seenJob[item.GenerationJobID], seenMedia[item.MediaID] = true, true, true, true
	}
	return true
}

// PrepareAutoVisionSet only snapshots a complete selection. No item here owns
// a GPU lease or represents an assessment; workers must not consume this table
// until per-item inference binding, recovery and aggregate fencing exist.
func (s *Store) PrepareAutoVisionSet(ctx context.Context, spec AutoVisionSetSpec) (bool, error) {
	if !validAutoVisionSet(spec) {
		return false, ErrAutoVerificationInvalid
	}
	encoded, err := json.Marshal(spec)
	if err != nil {
		return false, err
	}
	hash := sha256.Sum256(encoded)
	selection := hex.EncodeToString(hash[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var batchID int64
	var count int
	err = tx.QueryRowContext(ctx, `SELECT b.id,b.total_count FROM lora_auto_verifications av
	 JOIN lora_training_jobs t ON t.id=av.training_job_id AND t.user_id=av.user_id
	 JOIN lora_auto_verification_model_plans p ON p.training_job_id=t.id AND p.model_sha256=av.model_sha256 AND p.model_id=av.model_id
	 JOIN generation_batches b ON b.public_id=p.batch_id AND b.user_id=av.user_id AND b.request_id=p.request_id
	 JOIN lora_verifications v ON v.batch_id=b.id AND v.user_id=av.user_id AND v.training_job_id=t.id AND v.model_id=av.model_id AND v.request_sha256=p.plan_sha256
	 WHERE av.id=$1 AND av.user_id=$2 AND av.state='running' AND t.state='completed' AND p.state='submitted' AND b.public_id=$3 AND b.experiment_mode='lora_verification' AND b.cancellation_requested_at IS NULL
	 FOR UPDATE OF av FOR SHARE OF t,p,b,v`, spec.VerificationID, spec.UserID, spec.BatchPublicID).Scan(&batchID, &count)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrAutoVerificationConflict
	}
	if err != nil {
		return false, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.position,m.variant_index,m.job_public_id,COALESCE(g.state,'missing') FROM lora_verification_members m LEFT JOIN generation_jobs g ON g.id=m.job_id AND g.batch_id=m.batch_id AND g.user_id=$2 AND g.public_id=m.job_public_id WHERE m.batch_id=$1 ORDER BY m.position`, batchID, spec.UserID)
	if err != nil {
		return false, err
	}
	total, variant := 0, 0
	for rows.Next() {
		var position, variantIndex int
		var jobID, state string
		if err = rows.Scan(&position, &variantIndex, &jobID, &state); err != nil {
			rows.Close()
			return false, err
		}
		total++
		if position != total || state != "completed" {
			rows.Close()
			return false, ErrAutoVerificationConflict
		}
		if variantIndex == 0 {
			continue
		}
		if variant >= len(spec.Items) || spec.Items[variant].Position != position || spec.Items[variant].GenerationJobID != jobID {
			rows.Close()
			return false, ErrAutoVerificationConflict
		}
		variant++
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, err
	}
	if total != count || variant != len(spec.Items) {
		return false, ErrAutoVerificationConflict
	}
	locked, err := tx.QueryContext(ctx, `SELECT m.position,m.variant_index,m.job_public_id FROM lora_verification_members m JOIN generation_jobs g ON g.id=m.job_id AND g.batch_id=m.batch_id AND g.user_id=$2 AND g.public_id=m.job_public_id AND g.state='completed' WHERE m.batch_id=$1 ORDER BY m.position FOR SHARE OF m,g`, batchID, spec.UserID)
	if err != nil {
		return false, err
	}
	lockedCount, lockedVariants := 0, 0
	for locked.Next() {
		var position, variantIndex int
		var jobID string
		if err = locked.Scan(&position, &variantIndex, &jobID); err != nil {
			locked.Close()
			return false, err
		}
		lockedCount++
		if position != lockedCount {
			locked.Close()
			return false, ErrAutoVerificationConflict
		}
		if variantIndex != 0 {
			if lockedVariants >= len(spec.Items) || spec.Items[lockedVariants].Position != position || spec.Items[lockedVariants].GenerationJobID != jobID {
				locked.Close()
				return false, ErrAutoVerificationConflict
			}
			lockedVariants++
		}
	}
	err = locked.Err()
	locked.Close()
	if err != nil {
		return false, err
	}
	if lockedCount != count || lockedVariants != len(spec.Items) {
		return false, ErrAutoVerificationConflict
	}
	for _, item := range spec.Items {
		source := AutoVerificationInferenceSource{SnapshotID: spec.SnapshotID, SnapshotSHA256: spec.SnapshotSHA256, GenerationJobID: item.GenerationJobID, MediaID: item.MediaID, MediaSHA256: item.MediaSHA256, Assets: spec.Assets}
		if err = checkAutoVerificationInferenceSource(ctx, tx, spec.VerificationID, spec.UserID, source); err != nil {
			return false, err
		}
	}
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT selection_sha256 FROM lora_auto_vision_sets WHERE verification_id=$1 AND user_id=$2`, spec.VerificationID, spec.UserID).Scan(&existing)
	if err == nil {
		if existing != selection {
			return false, ErrAutoVerificationConflict
		}
		return false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_vision_sets(verification_id,user_id,batch_id,snapshot_id,snapshot_sha256,selection_sha256,expected_count) VALUES($1,$2,$3,$4,$5,$6,$7)`, spec.VerificationID, spec.UserID, batchID, spec.SnapshotID, spec.SnapshotSHA256, selection, len(spec.Items)); err != nil {
		return false, err
	}
	for index, asset := range spec.Assets {
		if _, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_vision_set_assets(verification_id,position,asset_id,asset_sha256) VALUES($1,$2,$3,$4)`, spec.VerificationID, index, asset.ID, asset.SHA256); err != nil {
			return false, err
		}
	}
	for _, item := range spec.Items {
		if _, err = tx.ExecContext(ctx, `INSERT INTO lora_auto_vision_items(id,verification_id,position,generation_job_public_id,media_id,media_sha256) VALUES($1,$2,$3,$4,$5,$6)`, item.ID, spec.VerificationID, item.Position, item.GenerationJobID, item.MediaID, item.MediaSHA256); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}
