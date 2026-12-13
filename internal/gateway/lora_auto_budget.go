package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"ai-access-gateway/internal/store"
)

// Reserve only from the already frozen and authenticated per-model values.
// This helper does not upload, submit or modify the frozen catalog.
func (a *App) reserveLoraAutoInputBudget(ctx context.Context, userID int64, jobID, modelID string) (store.LoraAutoBudgetReservation, bool, error) {
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, userID, jobID)
	if err != nil {
		return store.LoraAutoBudgetReservation{}, false, err
	}
	if !snapshot.CatalogSHA256.Valid || !snapshot.CatalogCount.Valid {
		return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(snapshot.CatalogCipher, autoCatalogAAD(userID, jobID))
	if err != nil {
		return store.LoraAutoBudgetReservation{}, false, err
	}
	defer clear(plain)
	var catalog []autoPlannerModel
	if autoHash(plain) != snapshot.CatalogSHA256.String || json.Unmarshal(plain, &catalog) != nil || int64(len(catalog)) != snapshot.CatalogCount.Int64 {
		return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
	}
	var selected *autoPlannerModel
	seen := map[string]bool{}
	for i := range catalog {
		entry := &catalog[i]
		if entry.ID == "" || seen[entry.ID] || (entry.State != "eligible" && entry.State != "skipped") {
			return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
		}
		seen[entry.ID] = true
		if entry.ID == modelID && entry.State == "eligible" {
			selected = entry
		}
	}
	if selected == nil {
		return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
	}
	plan, digest, err := loraVerificationRequest(selected.Values)
	if err != nil || !isAutoBatchV1Plan(plan) {
		return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
	}
	members, err := plan.Members()
	if err != nil {
		return store.LoraAutoBudgetReservation{}, false, err
	}
	input, err := a.store.LoraAutoInputPlan(ctx, userID, jobID, modelID)
	if errors.Is(err, sql.ErrNoRows) {
		// Exhaustion cancels and unpins the asset. A later cleanup must not
		// erase the durable decision or cause a fresh upload/reservation.
		b, lookupErr := a.store.LoraAutoExhaustedBudget(ctx, userID, jobID, modelID)
		if lookupErr != nil {
			return store.LoraAutoBudgetReservation{}, false, lookupErr
		}
		requestID, batchID := autoPlannerIDs(jobID, modelID)
		name := selected.Values.Get("input_image")
		prefix := comfyUploadNamespace(a.comfyClientID(userID)) + "/gateway-" + b.InputID
		if b.UserID != userID || b.JobID != jobID || b.ModelID != modelID || b.RequestID != requestID || b.BatchID != batchID || b.CatalogSHA256 != snapshot.CatalogSHA256.String || b.RequestSHA256 != digest || b.ImageCount != len(members) || b.State != "budget_exhausted" || selected.Values.Get("lora_verification_source") != jobID || selected.Values.Get("model") != modelID || selected.Values.Get("client_request_id") != requestID || (name != prefix+".png" && name != prefix+".jpg" && name != prefix+".webp") || a.validateGenerationImage(name, userID) != nil {
			return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
		}
		for i := 2; i <= 10; i++ {
			if selected.Values.Get("input_image_"+strconv.Itoa(i)) != "" {
				return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
			}
		}
		return b, false, nil
	}
	if err != nil {
		return store.LoraAutoBudgetReservation{}, false, err
	}
	if snapshot.CatalogSHA256.String != input.CatalogSHA256 {
		return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
	}
	bound, boundDigest, err := a.autoFluxValuesWithInput(selected.Values, input)
	if err != nil || boundDigest != digest || bound.Encode() != selected.Values.Encode() {
		return store.LoraAutoBudgetReservation{}, false, store.ErrAutoVerificationConflict
	}
	return a.store.ReserveLoraAutoBudget(ctx, userID, jobID, modelID, digest, len(members))
}
