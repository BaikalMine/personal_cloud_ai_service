package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

func selectLoraAutoReference(manifest domain.LoraDatasetManifest) (domain.LoraDatasetImage, error) {
	if err := validateLoraDatasetManifest(manifest); err != nil {
		return domain.LoraDatasetImage{}, err
	}
	for _, image := range manifest.Images {
		if image.InTraining() {
			return image, nil
		}
	}
	return domain.LoraDatasetImage{}, store.ErrLoraDatasetAsset
}

// The caller must place these values in the catalog before it is encrypted and
// frozen; changing an already-frozen digest is never a valid recovery path.
func (a *App) autoFluxValuesWithInput(values url.Values, p store.LoraAutoInputPlan) (url.Values, string, error) {
	if a == nil || values.Get("lora_verification_source") != p.JobID || values.Get("model") != p.ModelID || values.Get("client_request_id") != p.RequestID || p.UserID <= 0 {
		return nil, "", store.ErrAutoVerificationConflict
	}
	name := p.Subfolder + "/" + p.Filename
	if err := a.validateGenerationImage(name, p.UserID); err != nil {
		return nil, "", err
	}
	if old := values.Get("input_image"); old != "" && old != name {
		return nil, "", store.ErrAutoVerificationConflict
	}
	for i := 2; i <= 10; i++ {
		if values.Get("input_image_"+strconv.Itoa(i)) != "" {
			return nil, "", store.ErrAutoVerificationConflict
		}
	}
	bound := cloneGenerationValues(values)
	bound.Set("input_image", name)
	_, digest, err := loraVerificationRequest(bound)
	if err != nil {
		return nil, "", err
	}
	return bound, digest, nil
}

// Resolve the deterministic name without creating a reservation or uploading.
// This may run before the catalog is frozen; CatalogSHA256 is filled later.
func (a *App) loraAutoInputIdentity(userID int64, jobID, modelID string, snapshot domain.LoraDatasetSnapshot, image domain.LoraDatasetImage, asset domain.LoraDatasetAsset) (store.LoraAutoInputPlan, error) {
	if a == nil || userID <= 0 || snapshot.UserID != userID || asset.UserID != userID || !image.InTraining() || image.ID == "" || image.AssetID != asset.ID || snapshot.ID == "" || snapshot.Hash == "" || asset.Hash == "" || asset.SizeBytes <= 0 {
		return store.LoraAutoInputPlan{}, store.ErrAutoVerificationInvalid
	}
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp"}[asset.MIMEType]
	if ext == "" {
		return store.LoraAutoInputPlan{}, store.ErrLoraDatasetAsset
	}
	identity, err := json.Marshal([]any{"lora-auto-input-v1", userID, jobID, modelID, snapshot.ID, snapshot.Hash, image.ID, asset.ID, asset.Hash})
	if err != nil {
		return store.LoraAutoInputPlan{}, err
	}
	inputID := autoHash(identity)
	requestID, batchID := autoPlannerIDs(jobID, modelID)
	return store.LoraAutoInputPlan{UserID: userID, JobID: jobID, ModelID: modelID, SnapshotID: snapshot.ID, SnapshotSHA256: snapshot.Hash, ImageID: image.ID, AssetID: asset.ID, AssetSHA256: asset.Hash, InputID: inputID, Filename: "gateway-" + inputID + ext, Subfolder: comfyUploadNamespace(a.comfyClientID(userID)), RequestID: requestID, BatchID: batchID, SizeBytes: asset.SizeBytes}, nil
}

// Resolve before catalog freeze without reserving quota or uploading anything.
func (a *App) resolveLoraAutoReference(ctx context.Context, userID int64, jobID, modelID string) (store.LoraAutoInputPlan, domain.LoraDatasetSnapshot, error) {
	var empty domain.LoraDatasetSnapshot
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 {
		return store.LoraAutoInputPlan{}, empty, store.ErrAutoVerificationInvalid
	}
	job, err := a.store.LoraTrainingJobByPublicID(ctx, jobID, userID, false)
	if err != nil {
		return store.LoraAutoInputPlan{}, empty, err
	}
	if job.Family != "flux2-klein" || job.DatasetSnapshotID == "" || job.DatasetSnapshotHash == "" {
		return store.LoraAutoInputPlan{}, empty, store.ErrLoraVerificationSource
	}
	snapshot, err := a.store.LoraDatasetSnapshot(ctx, userID, job.DatasetSnapshotID)
	if err != nil {
		return store.LoraAutoInputPlan{}, empty, err
	}
	if snapshot.Hash != job.DatasetSnapshotHash {
		return store.LoraAutoInputPlan{}, empty, store.ErrAutoVerificationConflict
	}
	manifest, err := a.decodeLoraDatasetManifest(snapshot.ManifestCipher)
	if err != nil {
		return store.LoraAutoInputPlan{}, empty, err
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return store.LoraAutoInputPlan{}, empty, err
	}
	digest := autoHash(encoded)
	clear(encoded)
	if digest != snapshot.Hash {
		return store.LoraAutoInputPlan{}, empty, store.ErrAutoVerificationConflict
	}
	image, err := selectLoraAutoReference(manifest)
	if err != nil {
		return store.LoraAutoInputPlan{}, empty, err
	}
	asset, err := a.store.LoraSnapshotAsset(ctx, userID, snapshot.ID, snapshot.Hash, image.AssetID, snapshot.ManifestCipher)
	if err != nil {
		return store.LoraAutoInputPlan{}, empty, err
	}
	p, err := a.loraAutoInputIdentity(userID, jobID, modelID, snapshot, image, asset)
	if err != nil { return store.LoraAutoInputPlan{}, empty, err }
	return p, snapshot, nil
}

// Prepare only. Selection is deterministic and checks the frozen owner-bound
// manifest and catalog. A future uploader must rehash decrypted asset bytes.
func (a *App) prepareLoraAutoInputPlan(ctx context.Context, userID int64, jobID, modelID string) (store.LoraAutoInputPlan, bool, error) {
	p, snapshot, err := a.resolveLoraAutoReference(ctx, userID, jobID, modelID)
	if err != nil { return store.LoraAutoInputPlan{}, false, err }
	plan, err := a.store.AutoVerificationPlanSnapshot(ctx, userID, jobID)
	if err != nil {
		return store.LoraAutoInputPlan{}, false, err
	}
	if !plan.CatalogSHA256.Valid || !plan.CatalogCount.Valid || !plan.EligibleCount.Valid {
		return store.LoraAutoInputPlan{}, false, store.ErrAutoVerificationConflict
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(plan.CatalogCipher, autoCatalogAAD(userID, jobID))
	if err != nil {
		return store.LoraAutoInputPlan{}, false, err
	}
	defer clear(plain)
	var catalog []loraAutoTestModel
	if autoHash(plain) != plan.CatalogSHA256.String || json.Unmarshal(plain, &catalog) != nil || int64(len(catalog)) != plan.CatalogCount.Int64 {
		return store.LoraAutoInputPlan{}, false, store.ErrAutoVerificationConflict
	}
	matches, eligible := 0, 0
	seen := map[string]bool{}
	previous := ""
	for i, entry := range catalog {
		if entry.ID == "" || seen[entry.ID] || i > 0 && entry.ID <= previous || (entry.State != "eligible" && entry.State != "skipped") {
			return store.LoraAutoInputPlan{}, false, store.ErrAutoVerificationConflict
		}
		seen[entry.ID], previous = true, entry.ID
		if entry.State == "eligible" {
			eligible++
			if entry.ID == modelID {
				matches++
			}
		}
	}
	if matches != 1 || int64(eligible) != plan.EligibleCount.Int64 {
		return store.LoraAutoInputPlan{}, false, store.ErrAutoVerificationConflict
	}
	p.CatalogSHA256 = plan.CatalogSHA256.String
	quota := store.ComfyInputQuota{UserBytes: maxComfyInputUserBytes, GlobalBytes: maxComfyInputGlobalBytes, UserFiles: maxComfyInputUserFiles, GlobalFiles: maxComfyInputGlobalFiles}
	return a.store.CreateLoraAutoInputPlan(ctx, p, snapshot.ManifestCipher, plan.CatalogSHA256.String, plan.CatalogCipher, quota)
}

// Lookup only: this method never uploads, dispatches or treats a missing file
// as proof that an earlier upload did not happen.
func (a *App) recoverLoraAutoInput(ctx context.Context, userID int64, jobID, modelID string) error {
	p, err := a.store.LoraAutoInputPlan(ctx, userID, jobID, modelID)
	if err != nil {
		return err
	}
	if p.State == "bound" {
		return nil
	}
	if p.State != "unknown" && p.State != "stored" {
		return store.ErrAutoVerificationConflict
	}
	if err := a.store.CheckLoraAutoInputUpload(ctx, userID, jobID, modelID); err != nil {
		return err
	}
	size, digest, err := a.comfyStoredInputFingerprint(ctx, comfyUploadAsset{Filename: p.Filename, Subfolder: p.Subfolder})
	if err != nil {
		return errors.Join(errAutoBatchUnconfirmed, err)
	}
	if size != p.SizeBytes || digest != p.AssetSHA256 {
		return store.ErrAutoVerificationConflict
	}
	if p.State == "stored" {
		return a.store.RefreshLoraAutoInputRetention(ctx, userID, jobID, modelID, p.InputID, digest, size, a.retentionPolicy().ComfyInputs)
	}
	return a.store.ConfirmLoraAutoInputUpload(ctx, userID, jobID, modelID, p.InputID, digest, size, a.retentionPolicy().ComfyInputs)
}
