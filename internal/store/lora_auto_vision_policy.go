package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// The source is the trained artifact, whose catalog group is fixed by its
// Trained/<family>/... location. Missing policies mean unrestricted access.
func checkAutoVisionGenerationPolicy(ctx context.Context, tx *sql.Tx, userID int64, role, family, workflow, model string) error {
	if workflow == "" || model == "" {
		return ErrGPUWorkConflict
	}
	var group string
	switch family {
	case "krea2":
		group = "Обученные Krea2"
	case "flux2-klein":
		group = "Flux2"
	default:
		return ErrGPUWorkConflict
	}
	if role == "admin" {
		return nil
	}
	// Materialize the default row so concurrent upserts serialize even when
	// there was no policy at the start of this transaction.
	if _, err := tx.ExecContext(ctx, `INSERT INTO quick_generation_access_policies(user_id) VALUES($1) ON CONFLICT(user_id) DO NOTHING`, userID); err != nil {
		return err
	}
	var presets, models, krea, flux []byte
	if err := tx.QueryRowContext(ctx, `SELECT preset_ids,model_ids,krea_lora_groups,flux_lora_groups FROM quick_generation_access_policies WHERE user_id=$1 FOR SHARE`, userID).Scan(&presets, &models, &krea, &flux); err != nil {
		return err
	}
	allows := func(raw []byte, value string) bool {
		var items []string
		if json.Unmarshal(raw, &items) != nil {
			return false
		}
		if len(items) == 0 {
			return true
		}
		for _, item := range items {
			if item == value {
				return true
			}
		}
		return false
	}
	groups := krea
	if family == "flux2-klein" {
		groups = flux
	}
	if !allows(presets, workflow) || !allows(models, model) || !allows(groups, group) {
		return ErrGPUWorkConflict
	}
	return nil
}
