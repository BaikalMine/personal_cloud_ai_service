package gateway

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/promptassistant"
)

var errAutoVisionPlanUnavailable = errors.New("automatic vision plan unavailable")

type autoVisionPlanItem struct {
	Position        int
	CaseIndex       int
	VariantIndex    int
	Weight          string
	Seed            int64
	GenerationJobID string
	MediaID         int64
	MediaSHA256     string
}

// This plan is only a snapshot for inspection. It does not reserve images,
// acquire a GPU lease, enqueue inference or establish durable membership.
type autoVisionPlan struct {
	BatchPublicID     string
	SnapshotID        string
	SnapshotSHA256    string
	ReferenceAssetIDs []string
	Items             []autoVisionPlanItem
}

func hasLoraHeldOutReferences(manifest domain.LoraDatasetManifest) bool {
	for _, image := range manifest.Images {
		if image.ReferenceOnly {
			return true
		}
	}
	return false
}

func selectAutoVisionReferences(manifest domain.LoraDatasetManifest) ([]string, error) {
	ids := make([]string, 0, promptassistant.ReferenceAssessmentMaxReferences)
	seen := map[string]bool{}
	hasHeldOut := hasLoraHeldOutReferences(manifest)
	for _, image := range manifest.Images {
		if hasHeldOut && !image.ReferenceOnly || !hasHeldOut && !image.InTraining() {
			continue
		}
		if image.AssetID == "" {
			return nil, errAutoVisionPlanUnavailable
		}
		if seen[image.AssetID] {
			continue
		}
		seen[image.AssetID] = true
		if len(ids) < promptassistant.ReferenceAssessmentMaxReferences {
			ids = append(ids, image.AssetID)
		}
	}
	if len(ids) == 0 {
		return nil, errAutoVisionPlanUnavailable
	}
	return ids, nil
}

// selectAutoVisionVariants requires a fully completed, intact batch and exactly
// one owner-scoped image for each LoRA member. Baselines are never assessed.
func selectAutoVisionVariants(batch domain.GenerationBatch, verification domain.LoraVerification, outputs map[string][]domain.GenerationOutputSource, now time.Time) ([]autoVisionPlanItem, error) {
	if batch.CancellationRequestedAt != nil || batch.TotalCount < 2 || batch.TotalCount > 20 || len(verification.Members) != batch.TotalCount || batch.ActiveCount != 0 || batch.DraftCount != 0 || batch.FailedCount != 0 || batch.CancelledCount != 0 || batch.ExpiredCount != 0 || batch.MissingCount != 0 || batch.CompletedCount != batch.TotalCount {
		return nil, errAutoVisionPlanUnavailable
	}
	items := make([]autoVisionPlanItem, 0, batch.TotalCount)
	seenJobs := map[string]bool{}
	seenMedia := map[int64]bool{}
	seenVariants := map[[2]int]bool{}
	baselineSeeds := map[int]int64{}
	for i, member := range verification.Members {
		key := [2]int{member.CaseIndex, member.VariantIndex}
		if member.Position != i+1 || member.JobID == nil || member.JobPublicID == "" || seenJobs[member.JobPublicID] || member.State != "completed" || member.CaseIndex < 0 || member.CaseIndex > 9 || member.VariantIndex < 0 || member.VariantIndex > 4 || seenVariants[key] {
			return nil, errAutoVisionPlanUnavailable
		}
		seenJobs[member.JobPublicID] = true
		seenVariants[key] = true
		if member.VariantIndex == 0 {
			if member.Weight != "0" {
				return nil, errAutoVisionPlanUnavailable
			}
			baselineSeeds[member.CaseIndex] = member.Seed
			continue
		}
		weight, valid := domain.LoraVerificationWeight(member.Weight)
		seed, hasBaseline := baselineSeeds[member.CaseIndex]
		if !valid || weight != member.Weight || !hasBaseline || seed != member.Seed {
			return nil, errAutoVisionPlanUnavailable
		}
		matches := outputs[member.JobPublicID]
		if len(matches) != 1 {
			return nil, errAutoVisionPlanUnavailable
		}
		media := matches[0]
		digest, err := hex.DecodeString(media.ContentHash)
		if err != nil || len(digest) != 32 || hex.EncodeToString(digest) != media.ContentHash || media.MediaID <= 0 || seenMedia[media.MediaID] || media.MediaType != "image" || media.SizeBytes <= 0 || !media.ExpiresAt.After(now) {
			return nil, errAutoVisionPlanUnavailable
		}
		seenMedia[media.MediaID] = true
		items = append(items, autoVisionPlanItem{Position: member.Position, CaseIndex: member.CaseIndex, VariantIndex: member.VariantIndex, Weight: member.Weight, Seed: member.Seed, GenerationJobID: member.JobPublicID, MediaID: media.MediaID, MediaSHA256: media.ContentHash})
	}
	if len(items) == 0 {
		return nil, errAutoVisionPlanUnavailable
	}
	return items, nil
}

// buildAutoVisionPlan is dormant. The caller must not treat its read-only
// result as an admission or a durable enqueue; every source must be rechecked.
func (a *App) buildAutoVisionPlan(ctx context.Context, userID int64, trainingID, modelID string) (autoVisionPlan, error) {
	var result autoVisionPlan
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 {
		return result, errAutoVisionPlanUnavailable
	}
	user, err := a.store.UserByID(ctx, userID)
	if err != nil {
		return result, err
	}
	if user.Disabled || user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) || !taskAccessScope(&user).Training || !user.CanUseService("quick_generation") {
		return result, errAutoVisionPlanUnavailable
	}
	training, err := a.store.LoraTrainingJobByPublicID(ctx, trainingID, userID, false)
	if err != nil {
		return result, err
	}
	plan, err := a.store.AutoVerificationModelPlan(ctx, userID, trainingID, modelID)
	if err != nil {
		return result, err
	}
	if plan.State != "submitted" {
		return result, errAutoVisionPlanUnavailable
	}
	verification, err := a.store.LoraVerificationByBatch(ctx, userID, plan.BatchID)
	if err != nil {
		return result, err
	}
	batch, err := a.store.GenerationBatchByPublicID(ctx, userID, plan.BatchID)
	if err != nil {
		return result, err
	}
	if !autoResultHasBinding(training, plan, verification, batch) || training.DatasetSnapshotID == "" || verification.DatasetSnapshotID != training.DatasetSnapshotID || verification.DatasetSnapshotHash != training.DatasetSnapshotHash {
		return result, errAutoVisionPlanUnavailable
	}
	snapshot, err := a.store.LoraDatasetSnapshot(ctx, userID, training.DatasetSnapshotID)
	if err != nil {
		return result, err
	}
	if snapshot.Hash != training.DatasetSnapshotHash {
		return result, errAutoVisionPlanUnavailable
	}
	manifest, err := a.decodeLoraDatasetManifest(snapshot.ManifestCipher)
	if err != nil {
		return result, err
	}
	plain, err := json.Marshal(manifest)
	if err != nil {
		return result, err
	}
	digest := autoVisionHash(plain)
	clear(plain)
	if digest != snapshot.Hash || manifest.Settings.TriggerWord != training.TriggerWord || manifest.Settings.ConceptType != training.ConceptType {
		return result, errAutoVisionPlanUnavailable
	}
	refs, err := selectAutoVisionReferences(manifest)
	if err != nil {
		return result, err
	}
	outputs := make(map[string][]domain.GenerationOutputSource)
	for _, member := range verification.Members {
		if member.VariantIndex <= 0 || member.JobID == nil || member.State != "completed" {
			continue
		}
		outputs[member.JobPublicID], err = a.store.GenerationOutputSources(ctx, userID, member.JobPublicID, 0)
		if err != nil {
			return result, err
		}
	}
	items, err := selectAutoVisionVariants(batch, verification, outputs, time.Now())
	if err != nil {
		return result, err
	}
	return autoVisionPlan{BatchPublicID: batch.PublicID, SnapshotID: snapshot.ID, SnapshotSHA256: snapshot.Hash, ReferenceAssetIDs: refs, Items: items}, nil
}
