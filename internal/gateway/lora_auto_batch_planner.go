package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

// Extra fields are part of the frozen snapshot; the executor also reads its
// ID, Name, State and Reason through loraAutoTestModel.
type autoPlannerModel struct {
	loraAutoTestModel
	Values        url.Values               `json:"values,omitempty"`
	ProfileSHA256 string                   `json:"profile_sha256,omitempty"`
	Artifact      *domain.LoraFileIdentity `json:"artifact,omitempty"`
}

func autoPlannerIDs(jobID, modelID string) (string, string) {
	identity, _ := json.Marshal([]string{"lora-auto-batch-v1", jobID, modelID})
	sum := sha256.Sum256(identity)
	digest := hex.EncodeToString(sum[:])
	return "avreq_" + digest, "avbatch_" + digest
}

func autoPlannerCatalog(job domain.LoraTrainingJob, view loraUseView, catalog generationModelCatalog, plan domain.LoraVerificationPlan) ([]autoPlannerModel, error) {
	if job.Provenance == nil || job.Provenance.Artifact == nil {
		return nil, store.ErrLoraVerificationSource
	}
	if _, err := domain.NormalizeLoraVerificationPlan(plan); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	items := loraAutoTestModels(view.Models)
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	result := make([]autoPlannerModel, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item.ID == "" || seen[item.ID] {
			return nil, store.ErrAutoVerificationConflict
		}
		seen[item.ID] = true
		entry := autoPlannerModel{loraAutoTestModel: item}
		if item.State == "eligible" {
			model, ok := catalog.byID[item.ID]
			if !ok || !model.Available || model.ID != item.ID {
				return nil, store.ErrAutoVerificationConflict
			}
			values := url.Values{}
			manifest := krea2TextWorkflowManifest()
			if job.Family == "flux2-klein" {
				manifest = flux2EditWorkflowManifest()
			}
			for _, parameter := range manifest.Parameters {
				if parameter.Name == "" || parameter.Default == nil {
					continue
				}
				switch parameter.Default.(type) {
				case string, bool, int, int64, float64:
					values.Set(parameter.Name, fmt.Sprint(parameter.Default))
				default:
					return nil, store.ErrAutoVerificationConflict
				}
			}
			for key, value := range loraGenerationSourceValues(job, view, model) {
				values.Set(key, value)
			}
			for _, name := range []string{"detail_enabled", "color_transfer", "image_filter_enabled", "krea_sage_enabled", "krea_sage_allow_compile", "upscale_auto_denoise"} {
				values.Set(name, "false")
			}
			requestID, _ := autoPlannerIDs(job.PublicID, item.ID)
			values.Set("client_request_id", requestID)
			values.Set("lora_verification_source", job.PublicID)
			values.Set("lora_verification_plan", string(encoded))
			values.Set("seed", plan.Cases[0].Seed)
			values.Set("width", strconv.Itoa(job.Resolution))
			values.Set("height", strconv.Itoa(job.Resolution))
			entry.Values, entry.ProfileSHA256 = values, job.Provenance.ProfileSHA256
			artifact := *job.Provenance.Artifact
			entry.Artifact = &artifact
		}
		result = append(result, entry)
	}
	return result, nil
}

type autoPlannerStageOps struct {
	cancelled map[string]bool
	scheduled map[string]store.LoraAutoBudgetSlot
	fail      func(context.Context, string) error
	get       func(context.Context, string) (store.AutoVerificationModelPlan, error)
	make      func(context.Context, autoPlannerModel, string, string) (store.AutoVerificationModelPlan, error)
	put       func(context.Context, store.AutoVerificationModelPlan) (store.AutoVerificationModelPlan, bool, error)
}

// stageAutoPlannerCatalog stops at the first failure so all retries allocate the
// budget in the same frozen order, including after a crash or concurrent run.
func stageAutoPlannerCatalog(ctx context.Context, jobID string, flux bool, items []autoPlannerModel, ops autoPlannerStageOps) error {
	for _, item := range items {
		if item.State == "skipped" {
			continue
		}
		if item.State != "eligible" {
			return store.ErrAutoVerificationConflict
		}
		slot, scheduled := ops.scheduled[item.ID]
		if ops.cancelled[item.ID] || scheduled && (slot.State == "failed" || slot.State == "budget_exhausted") {
			_, err := ops.get(ctx, item.ID)
			if !errors.Is(err, sql.ErrNoRows) {
				if err != nil {
					return err
				}
				return store.ErrAutoVerificationConflict
			}
			continue
		}
		requestID, batchID := autoPlannerIDs(jobID, item.ID)
		plan, digest, err := loraVerificationRequest(item.Values)
		if err != nil || item.Values.Get("lora_verification_source") != jobID || item.Values.Get("model") != item.ID || item.Values.Get("client_request_id") != requestID {
			return store.ErrAutoVerificationConflict
		}
		members, err := plan.Members()
		if err != nil {
			return store.ErrAutoVerificationConflict
		}
		valid := func(p store.AutoVerificationModelPlan) bool {
			if p.RequestID != requestID || p.BatchID != batchID || p.ModelID != item.ID || p.PlanSHA256 != digest {
				return false
			}
			if flux && item.Values.Get("input_image") == "" {
				return p.State == "skipped" && p.Reason == "reference_unavailable" && p.ImageCount == 0
			}
			switch p.State {
			case "prepared", "unknown", "submitted":
				return p.ImageCount == len(members) && p.Reason == ""
			case "budget_exhausted":
				return p.ImageCount == len(members) && p.Reason == "budget_exhausted"
			}
			return false
		}
		existing, err := ops.get(ctx, item.ID)
		if err == nil {
			if !valid(existing) {
				return store.ErrAutoVerificationConflict
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		prepared, err := ops.make(ctx, item, requestID, batchID)
		if err != nil {
			if scheduled && slot.State == "reserved" && ops.fail != nil {
				if markErr := ops.fail(ctx, item.ID); markErr == nil {
					continue
				}
			}
			return err
		}
		if !valid(prepared) {
			return store.ErrAutoVerificationConflict
		}
		saved, _, err := ops.put(ctx, prepared)
		if err != nil {
			return err
		}
		if !valid(saved) {
			return store.ErrAutoVerificationConflict
		}
	}
	return nil
}

// planAutoVerification freezes one authenticated catalog and stages its
// eligible models only. It is called by the opt-in worker, not by a route.
func (a *App) planAutoVerification(ctx context.Context, userID int64, jobID string) error {
	user, err := a.store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if user.Disabled || user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) || !taskAccessScope(&user).Training || !user.CanUseService("quick_generation") {
		return errLoraUseScopeDenied
	}
	job, err := a.store.LoraTrainingJobByPublicID(ctx, jobID, userID, false)
	if err != nil {
		return err
	}
	if job.State != domain.LoraTrainingCompleted || (job.Family != "krea2" && job.Family != "flux2-klein") {
		return store.ErrLoraVerificationSource
	}
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, userID, jobID)
	if err != nil {
		return err
	}
	base, err := a.contentCipher.DecryptBytesWithAAD(snapshot.PlanCipher, []byte(fmt.Sprintf("lora-auto-plan:v1:%d:%s", userID, jobID)))
	if err != nil || autoHash(base) != snapshot.PlanSHA256 {
		return store.ErrAutoVerificationConflict
	}
	var raw domain.LoraVerificationPlan
	if json.Unmarshal(base, &raw) != nil {
		return store.ErrAutoVerificationConflict
	}
	plan, err := domain.NormalizeLoraVerificationPlan(raw)
	if err != nil {
		return store.ErrAutoVerificationConflict
	}
	canonical, err := json.Marshal(plan)
	if err != nil || !bytes.Equal(base, canonical) {
		return store.ErrAutoVerificationConflict
	}
	if !snapshot.CatalogSHA256.Valid {
		view, catalog, err := a.loraUseOptions(ctx, &user, job)
		if err != nil {
			return err
		}
		if view.State != "ready" && view.State != "no_compatible_models" && view.State != "no_models" {
			return store.ErrLoraVerificationSource
		}
		items, err := autoPlannerCatalog(job, view, catalog, plan)
		if err != nil {
			return err
		}
		if job.Family == "flux2-klein" {
			for i := range items {
				if items[i].State != "eligible" {
					continue
				}
				ref, _, err := a.resolveLoraAutoReference(ctx, userID, jobID, items[i].ID)
				if errors.Is(err, sql.ErrNoRows) || errors.Is(err, store.ErrLoraDatasetAsset) || errors.Is(err, store.ErrLoraVerificationSource) {
					continue
				}
				if err != nil {
					return err
				}
				values, _, err := a.autoFluxValuesWithInput(items[i].Values, ref)
				if err != nil {
					return err
				}
				items[i].Values = values
			}
		}
		plain, err := json.Marshal(items)
		if err != nil {
			return err
		}
		cipher, err := a.contentCipher.EncryptBytesWithAAD(plain, autoCatalogAAD(userID, jobID))
		if err != nil {
			return err
		}
		eligible := 0
		for _, item := range items {
			if item.State == "eligible" {
				eligible++
			}
		}
		if _, err := a.store.FreezeAutoVerificationCatalogWithEligible(ctx, userID, jobID, cipher, autoHash(plain), len(items), eligible); err != nil && !errors.Is(err, store.ErrAutoVerificationConflict) {
			return err
		}
		// A concurrent planner may have frozen a different valid snapshot first.
		snapshot, err = a.store.AutoVerificationPlanSnapshot(ctx, userID, jobID)
		if err != nil {
			return err
		}
	}
	if !snapshot.CatalogSHA256.Valid || !snapshot.CatalogCount.Valid {
		return store.ErrAutoVerificationConflict
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(snapshot.CatalogCipher, autoCatalogAAD(userID, jobID))
	if err != nil || autoHash(plain) != snapshot.CatalogSHA256.String {
		return store.ErrAutoVerificationConflict
	}
	var items []autoPlannerModel
	if json.Unmarshal(plain, &items) != nil || int64(len(items)) != snapshot.CatalogCount.Int64 {
		return store.ErrAutoVerificationConflict
	}
	seen := map[string]bool{}
	eligibleIDs := map[string]bool{}
	previous := ""
	eligible := 0
	for i, item := range items {
		if item.ID == "" || seen[item.ID] || i > 0 && item.ID <= previous {
			return store.ErrAutoVerificationConflict
		}
		seen[item.ID] = true
		previous = item.ID
		if item.State != "eligible" && item.State != "skipped" {
			return store.ErrAutoVerificationConflict
		}
		if item.State == "eligible" {
			eligible++
			eligibleIDs[item.ID] = true
			if item.Artifact == nil || job.Provenance == nil || job.Provenance.Artifact == nil || item.ProfileSHA256 != job.Provenance.ProfileSHA256 || *item.Artifact != *job.Provenance.Artifact {
				return store.ErrAutoVerificationConflict
			}
			parsed, _, err := loraVerificationRequest(item.Values)
			if err != nil {
				return store.ErrAutoVerificationConflict
			}
			encoded, err := json.Marshal(parsed)
			if err != nil || !bytes.Equal(base, encoded) {
				return store.ErrAutoVerificationConflict
			}
		}
	}
	if snapshot.EligibleCount.Valid && snapshot.EligibleCount.Int64 != int64(eligible) {
		return store.ErrAutoVerificationConflict
	}
	existing, err := a.store.ListAutoVerificationModelPlans(ctx, userID, jobID)
	if err != nil {
		return err
	}
	for _, model := range existing {
		if !eligibleIDs[model.ModelID] {
			return store.ErrAutoVerificationConflict
		}
	}
	if err := a.store.SetAutoVerificationEligibleCount(ctx, userID, jobID, snapshot.CatalogSHA256.String, len(items), eligible); err != nil {
		return err
	}
	var cancelled map[string]bool
	var scheduled map[string]store.LoraAutoBudgetSlot
	if job.Family == "flux2-klein" {
		cancelled, err = a.autoCancelledModels(ctx, userID, jobID, snapshot.CatalogSHA256.String, items)
		if err != nil {
			return err
		}
		available, exists, err := a.store.LoraAutoBudgetScheduleStatus(ctx, userID, jobID)
		if err != nil {
			return err
		}
		if available && (exists || len(existing) == 0) {
			var slots []store.LoraAutoBudgetSlot
			for _, item := range items {
				if item.State != "eligible" || item.Values.Get("input_image") == "" {
					continue
				}
				p, digest, err := loraVerificationRequest(item.Values)
				if err != nil {
					return err
				}
				members, err := p.Members()
				if err != nil {
					return err
				}
				requestID, batchID := autoPlannerIDs(jobID, item.ID)
				slots = append(slots, store.LoraAutoBudgetSlot{ModelID: item.ID, RequestID: requestID, BatchID: batchID, RequestSHA256: digest, ImageCount: len(members)})
			}
			if len(slots) > 0 {
				frozen, _, err := a.store.FreezeLoraAutoBudgetSchedule(ctx, userID, jobID, snapshot.CatalogSHA256.String, snapshot.CatalogCipher, slots)
				if err != nil {
					return err
				}
				scheduled = make(map[string]store.LoraAutoBudgetSlot, len(frozen))
				for _, slot := range frozen {
					scheduled[slot.ModelID] = slot
				}
			}
		}
	}
	ops := autoPlannerStageOps{
		cancelled: cancelled,
		scheduled: scheduled,
		fail: func(ctx context.Context, modelID string) error {
			_, err := a.store.SetLoraAutoBudgetSlotFailure(ctx, userID, jobID, modelID, false)
			return err
		},
		get: func(ctx context.Context, modelID string) (store.AutoVerificationModelPlan, error) {
			return a.store.AutoVerificationModelPlan(ctx, userID, jobID, modelID)
		},
		make: func(ctx context.Context, item autoPlannerModel, requestID, batchID string) (store.AutoVerificationModelPlan, error) {
			if job.Family == "flux2-klein" && item.Values.Get("input_image") == "" {
				_, digest, err := loraVerificationRequest(item.Values)
				if err != nil {
					return store.AutoVerificationModelPlan{}, err
				}
				cipher, err := a.contentCipher.EncryptBytesWithAAD([]byte(`{"reason":"reference_unavailable"}`), autoModelAAD(userID, jobID, item.ID, requestID, batchID))
				if err != nil {
					return store.AutoVerificationModelPlan{}, err
				}
				return store.AutoVerificationModelPlan{ModelID: item.ID, PlanSHA256: digest, PlanCipher: cipher, RequestID: requestID, BatchID: batchID, State: "skipped", Reason: "reference_unavailable"}, nil
			}
			if job.Family == "flux2-klein" {
				reservation, _, err := a.reserveLoraAutoInputBudget(ctx, userID, jobID, item.ID)
				if errors.Is(err, sql.ErrNoRows) {
					if _, _, err = a.prepareLoraAutoInputPlan(ctx, userID, jobID, item.ID); err != nil {
						return store.AutoVerificationModelPlan{}, err
					}
					reservation, _, err = a.reserveLoraAutoInputBudget(ctx, userID, jobID, item.ID)
				}
				if err != nil {
					return store.AutoVerificationModelPlan{}, err
				}
				if reservation.State == "budget_exhausted" {
					plan, digest, err := loraVerificationRequest(item.Values)
					if err != nil {
						return store.AutoVerificationModelPlan{}, err
					}
					members, err := plan.Members()
					if err != nil {
						return store.AutoVerificationModelPlan{}, err
					}
					cipher, err := a.contentCipher.EncryptBytesWithAAD([]byte(`{"reason":"budget_exhausted"}`), autoModelAAD(userID, jobID, item.ID, requestID, batchID))
					if err != nil {
						return store.AutoVerificationModelPlan{}, err
					}
					return store.AutoVerificationModelPlan{ModelID: item.ID, PlanSHA256: digest, PlanCipher: cipher, RequestID: requestID, BatchID: batchID, State: "prepared", ImageCount: len(members)}, nil
				}
				if reservation.State != "reserved" {
					return store.AutoVerificationModelPlan{}, store.ErrAutoVerificationConflict
				}
				if err := a.uploadLoraAutoInput(ctx, userID, jobID, item.ID); err != nil {
					return store.AutoVerificationModelPlan{}, err
				}
			}
			return a.makeAutoBatchSnapshot(ctx, &user, jobID, item.ID, requestID, batchID, item.Values)
		},
		put: func(ctx context.Context, p store.AutoVerificationModelPlan) (store.AutoVerificationModelPlan, bool, error) {
			if job.Family == "flux2-klein" && p.State != "skipped" {
				return a.store.PrepareFluxAutoVerificationModel(ctx, userID, jobID, p, snapshot.CatalogSHA256.String, snapshot.CatalogCipher)
			}
			return a.store.PrepareAutoVerificationModel(ctx, userID, jobID, p)
		},
	}
	return stageAutoPlannerCatalog(ctx, jobID, job.Family == "flux2-klein", items, ops)
}
