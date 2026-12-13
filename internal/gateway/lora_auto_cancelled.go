package gateway

import (
	"context"
	"strings"

	"ai-access-gateway/internal/store"
)

// Cancellation is safe only for a durable pre-upload tombstone whose input
// and stable request identities match the authenticated frozen catalog.
func (a *App) autoCancelledModels(ctx context.Context, userID int64, jobID, catalogSHA string, catalog []autoPlannerModel) (map[string]bool, error) {
	inputs, err := a.store.ListCancelledLoraAutoInputs(ctx, userID, jobID)
	if err != nil { return nil, err }
	byID := make(map[string]autoPlannerModel, len(catalog))
	for _, item := range catalog {
		if item.ID == "" { return nil, store.ErrAutoVerificationConflict }
		if _, exists := byID[item.ID]; exists { return nil, store.ErrAutoVerificationConflict }
		byID[item.ID] = item
	}
	result := make(map[string]bool, len(inputs))
	for _, p := range inputs {
		item, exists := byID[p.ModelID]
		requestID, batchID := autoPlannerIDs(jobID, p.ModelID)
		name := item.Values.Get("input_image")
		prefix := comfyUploadNamespace(a.comfyClientID(userID)) + "/gateway-" + p.InputID
		if !exists || result[p.ModelID] || item.State != "eligible" || p.CatalogSHA256 != catalogSHA || p.RequestID != requestID || p.BatchID != batchID || item.Values.Get("client_request_id") != requestID || item.Values.Get("lora_verification_source") != jobID || item.Values.Get("model") != p.ModelID || (name != prefix+".png" && name != prefix+".jpg" && name != prefix+".webp") || a.validateGenerationImage(name, userID) != nil || strings.TrimSpace(p.InputID) == "" {
			return nil, store.ErrAutoVerificationConflict
		}
		if _, _, err := loraVerificationRequest(item.Values); err != nil { return nil, store.ErrAutoVerificationConflict }
		result[p.ModelID] = true
	}
	return result, nil
}
