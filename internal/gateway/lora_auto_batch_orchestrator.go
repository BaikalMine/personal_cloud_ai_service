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
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

var errAutoBatchUnconfirmed = errors.New("automatic verification submission is unconfirmed")

// This snapshot must be encrypted with autoModelAAD and persisted before submission.
type autoBatchSnapshot struct {
	Values         url.Values              `json:"values"`
	PreparedSHA256 string                  `json:"prepared_sha256"`
	ProfileSHA256  string                  `json:"profile_sha256"`
	Artifact       domain.LoraFileIdentity `json:"artifact"`
}

func autoModelAAD(userID int64, jobID, modelID, requestID, batchID string) []byte {
	value, _ := json.Marshal([]any{"lora-auto-model-v1", userID, jobID, modelID, requestID, batchID})
	return value
}

func autoCatalogAAD(userID int64, jobID string) []byte {
	return []byte(fmt.Sprintf("lora-auto-catalog:v1:%d:%s", userID, jobID))
}

func autoHash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

// makeAutoBatchSnapshot performs preparation only; it never reserves quota or enqueues.
func (a *App) makeAutoBatchSnapshot(ctx context.Context, user *User, jobID, modelID, requestID, batchID string, values url.Values) (store.AutoVerificationModelPlan, error) {
	if user == nil || !validGenerationRequestID(requestID) || !validGenerationRequestID(batchID) || values.Get("lora_verification_source") != jobID || values.Get("model") != modelID || values.Get("client_request_id") != requestID {
		return store.AutoVerificationModelPlan{}, store.ErrAutoVerificationInvalid
	}
	values = cloneGenerationValues(values)
	values.Del("csrf")
	values.Del("lora_verification_confirmation")
	values.Del("correlation_id")
	plan, digest, err := loraVerificationRequest(values)
	if err != nil {
		return store.AutoVerificationModelPlan{}, err
	}
	members, err := plan.Members()
	if err != nil {
		return store.AutoVerificationModelPlan{}, err
	}
	source, candidates, prepared, err := a.prepareLoraVerification(ctx, user, values, plan)
	if err != nil {
		return store.AutoVerificationModelPlan{}, err
	}
	if (source.Family != "krea2" && (source.Family != "flux2-klein" || values.Get("input_image") == "")) || source.Provenance == nil || source.Provenance.Artifact == nil || len(candidates) != len(members) {
		return store.AutoVerificationModelPlan{}, store.ErrLoraVerificationSource
	}
	if source.Family == "flux2-klein" && !autoFluxCandidatesHaveInput(candidates, values.Get("input_image")) {
		return store.AutoVerificationModelPlan{}, store.ErrAutoVerificationConflict
	}
	plain, err := json.Marshal(autoBatchSnapshot{Values: values, PreparedSHA256: prepared, ProfileSHA256: source.Provenance.ProfileSHA256, Artifact: *source.Provenance.Artifact})
	if err != nil {
		return store.AutoVerificationModelPlan{}, err
	}
	defer clear(plain)
	cipher, err := a.contentCipher.EncryptBytesWithAAD(plain, autoModelAAD(user.ID, jobID, modelID, requestID, batchID))
	if err != nil {
		return store.AutoVerificationModelPlan{}, err
	}
	return store.AutoVerificationModelPlan{ModelID: modelID, PlanSHA256: digest, PlanCipher: cipher, RequestID: requestID, BatchID: batchID, State: "prepared", ImageCount: len(members)}, nil
}

func autoFluxCandidatesHaveInput(candidates []generationBatchCandidate, input string) bool {
	if input == "" || len(candidates) == 0 { return false }
	for _, candidate := range candidates {
		names := generationJobInputNames(candidate.Input)
		if len(names) != 1 || names[0] != input { return false }
	}
	return true
}

type autoBatchOperations struct {
	lookup    func(context.Context) (string, error)
	prepare   func(context.Context) error
	begin     func(context.Context) (bool, error)
	submit    func(context.Context) (string, error)
	reconcile func(context.Context) (bool, error)
}

// An unknown outcome never permits resubmission.
func runAutoBatch(ctx context.Context, state, batchID string, ops autoBatchOperations) error {
	if state == "skipped" || state == "budget_exhausted" || state == "submitted" {
		return nil
	}
	if state != "prepared" && state != "unknown" {
		return store.ErrAutoVerificationConflict
	}
	lookup := func() error {
		found, err := ops.lookup(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return errAutoBatchUnconfirmed
		}
		if err != nil {
			return err
		}
		if found != batchID {
			return store.ErrAutoVerificationConflict
		}
		ok, err := ops.reconcile(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return errAutoBatchUnconfirmed
		}
		return nil
	}
	if state == "unknown" {
		return lookup()
	}
	// Preparation has no queue side effect. Keep transient preparation failures
	// retryable, but reconcile an already-existing batch before preparing again.
	if found, err := ops.lookup(ctx); err == nil {
		if found != batchID { return store.ErrAutoVerificationConflict }
		started, err := ops.begin(ctx)
		if err != nil { return err }
		if !started { return lookup() }
		return lookup()
	} else if !errors.Is(err, sql.ErrNoRows) { return err }
	if ops.prepare != nil { if err := ops.prepare(ctx); err != nil { return err } }
	// Once begin succeeds or its outcome is uncertain, no caller may retry submit.
	started, err := ops.begin(ctx)
	if err != nil {
		return err
	}
	if !started {
		return lookup()
	}
	if found, err := ops.lookup(ctx); err == nil {
		if found != batchID {
			return store.ErrAutoVerificationConflict
		}
		return lookup()
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	returned, err := ops.submit(ctx)
	if err == nil && returned != batchID {
		return store.ErrAutoVerificationConflict
	}
	if err != nil {
		// The transaction might have committed despite an error: lookup only.
		return lookup()
	}
	return lookup()
}

// orchestrateAutoVerificationSnapshot visits every eligible model in the frozen
// catalog. It is called only by the opt-in worker after preparation.
func (a *App) orchestrateAutoVerificationSnapshot(ctx context.Context, userID int64, jobID string) error {
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, userID, jobID)
	if err != nil {
		return err
	}
	if !snapshot.CatalogSHA256.Valid || !snapshot.CatalogCount.Valid {
		return store.ErrAutoVerificationConflict
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(snapshot.CatalogCipher, autoCatalogAAD(userID, jobID))
	defer clear(plain)
	if err != nil || autoHash(plain) != snapshot.CatalogSHA256.String {
		return store.ErrAutoVerificationConflict
	}
	var catalog []autoPlannerModel
	if json.Unmarshal(plain, &catalog) != nil || int64(len(catalog)) != snapshot.CatalogCount.Int64 {
		return store.ErrAutoVerificationConflict
	}
	job, err := a.store.LoraTrainingJobByPublicID(ctx, jobID, userID, false)
	if err != nil { return err }
	var cancelled map[string]bool
	var scheduled map[string]store.LoraAutoBudgetSlot
	if job.Family == "flux2-klein" {
		cancelled, err = a.autoCancelledModels(ctx, userID, jobID, snapshot.CatalogSHA256.String, catalog)
		if err != nil { return err }
		scheduled, err = a.readAutoFluxSchedule(ctx, userID, jobID, snapshot, catalog)
		if err != nil { return err }
	}
	plans, err := a.store.ListAutoVerificationModelPlans(ctx, userID, jobID)
	if err != nil {
		return err
	}
	byModel := make(map[string]store.AutoVerificationModelPlan, len(plans))
	for _, p := range plans {
		if _, exists := byModel[p.ModelID]; exists {
			return store.ErrAutoVerificationConflict
		}
		byModel[p.ModelID] = p
	}
	seen := make(map[string]bool, len(catalog))
	var pending []string
	for _, item := range catalog {
		if item.ID == "" || seen[item.ID] {
			return store.ErrAutoVerificationConflict
		}
		seen[item.ID] = true
		if item.State != "eligible" {
			continue
		}
		if _, exists := byModel[item.ID]; !exists {
			if cancelled[item.ID] { continue }
			if slot, ok := scheduled[item.ID]; ok && (slot.State == "failed" || slot.State == "budget_exhausted") { continue }
			return store.ErrAutoVerificationConflict
		}
		if cancelled[item.ID] { return store.ErrAutoVerificationConflict }
		if slot, ok := scheduled[item.ID]; ok && slot.State != "reserved" { return store.ErrAutoVerificationConflict }
		pending = append(pending, item.ID)
	}
	for id := range byModel {
		if !seen[id] {
			return store.ErrAutoVerificationConflict
		}
	}
	var failures []error
	for _, id := range pending {
		if err := a.orchestrateAutoVerificationModel(ctx, userID, jobID, id); err != nil {
			failures = append(failures, fmt.Errorf("model %s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

// orchestrateAutoVerificationModel processes an already snapshotted model only.
func (a *App) orchestrateAutoVerificationModel(ctx context.Context, userID int64, jobID, modelID string) error {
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
	if job.State != domain.LoraTrainingCompleted {
		return store.ErrLoraVerificationSource
	}
	model, err := a.store.AutoVerificationModelPlan(ctx, userID, jobID, modelID)
	if err != nil {
		return err
	}
	if model.State == "skipped" || model.State == "budget_exhausted" || model.State == "submitted" {
		return nil
	}
	if job.Family != "krea2" && job.Family != "flux2-klein" {
		return store.ErrLoraVerificationSource
	}
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, userID, jobID)
	if err != nil {
		return err
	}
	if !snapshot.CatalogSHA256.Valid || !snapshot.CatalogCount.Valid {
		return store.ErrAutoVerificationConflict
	}
	catalog, err := a.contentCipher.DecryptBytesWithAAD(snapshot.CatalogCipher, autoCatalogAAD(userID, jobID))
	defer clear(catalog)
	if err != nil || autoHash(catalog) != snapshot.CatalogSHA256.String {
		return store.ErrAutoVerificationConflict
	}
	var models []autoPlannerModel
	if json.Unmarshal(catalog, &models) != nil || int64(len(models)) != snapshot.CatalogCount.Int64 {
		return store.ErrAutoVerificationConflict
	}
	seen := map[string]bool{}
	var frozen *autoPlannerModel
	for i := range models {
		item := &models[i]
		if item.ID == "" || seen[item.ID] {
			return store.ErrAutoVerificationConflict
		}
		seen[item.ID] = true
		if item.ID == modelID && item.State == "eligible" {
			frozen = item
		}
	}
	if frozen == nil {
		return store.ErrAutoVerificationConflict
	}
	base, err := a.contentCipher.DecryptBytesWithAAD(snapshot.PlanCipher, []byte(fmt.Sprintf("lora-auto-plan:v1:%d:%s", userID, jobID)))
	defer clear(base)
	if err != nil || autoHash(base) != snapshot.PlanSHA256 {
		return store.ErrAutoVerificationConflict
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(model.PlanCipher, autoModelAAD(userID, jobID, modelID, model.RequestID, model.BatchID))
	defer clear(plain)
	if err != nil {
		return store.ErrAutoVerificationConflict
	}
	var saved autoBatchSnapshot
	if json.Unmarshal(plain, &saved) != nil || saved.Values.Get("lora_verification_source") != jobID || saved.Values.Get("model") != modelID || saved.Values.Get("client_request_id") != model.RequestID {
		return store.ErrAutoVerificationConflict
	}
	if job.Family == "flux2-klein" {
		requestID, batchID := autoPlannerIDs(jobID, modelID)
		if model.RequestID != requestID || model.BatchID != batchID || frozen.Values.Encode() != saved.Values.Encode() || frozen.ProfileSHA256 != saved.ProfileSHA256 || frozen.Artifact == nil || *frozen.Artifact != saved.Artifact { return store.ErrAutoVerificationConflict }
		input, err := a.store.LoraAutoInputPlan(ctx, userID, jobID, modelID)
		if err != nil { return err }
		bound, _, err := a.autoFluxValuesWithInput(saved.Values, input)
		if err != nil || bound.Encode() != saved.Values.Encode() || input.CatalogSHA256 != snapshot.CatalogSHA256.String || input.State != "stored" { return store.ErrAutoVerificationConflict }
	}
	plan, digest, err := loraVerificationRequest(saved.Values)
	if err != nil || digest != model.PlanSHA256 {
		return store.ErrAutoVerificationConflict
	}
	canonical, err := json.Marshal(plan)
	if err != nil || !bytes.Equal(base, canonical) {
		return store.ErrAutoVerificationConflict
	}
	members, err := plan.Members()
	if err != nil || len(members) != model.ImageCount || job.Provenance == nil || job.Provenance.Artifact == nil || job.Provenance.ProfileSHA256 != saved.ProfileSHA256 || *job.Provenance.Artifact != saved.Artifact {
		return store.ErrAutoVerificationConflict
	}
	var params domain.CreateGenerationBatchParams
	ops := autoBatchOperations{
		lookup: func(ctx context.Context) (string, error) {
			return a.store.LoraVerificationBatchByRequest(ctx, userID, model.RequestID)
		},
		begin: func(ctx context.Context) (bool, error) {
			if job.Family == "flux2-klein" { return a.store.BeginFluxAutoVerificationSubmission(ctx, userID, jobID, modelID) }
			return a.store.BeginAutoVerificationSubmission(ctx, userID, jobID, modelID)
		},
		reconcile: func(ctx context.Context) (bool, error) {
			if job.Family == "flux2-klein" {
				if err := a.store.BindLoraAutoInputBatch(ctx, userID, jobID, modelID); err != nil { return false, err }
				return true, nil
			}
			return a.store.ReconcileAutoVerificationSubmission(ctx, userID, jobID, modelID)
		},
		prepare: func(ctx context.Context) error {
			if job.Family == "flux2-klein" {
				if err := a.uploadLoraAutoInput(ctx, userID, jobID, modelID); err != nil { return err }
			}
			source, candidates, preparedHash, err := a.prepareLoraVerification(ctx, &user, saved.Values, plan)
			if err != nil {
				return err
			}
			if len(candidates) != len(members) || preparedHash != saved.PreparedSHA256 || source.Provenance == nil || source.Provenance.Artifact == nil || source.Provenance.ProfileSHA256 != saved.ProfileSHA256 || *source.Provenance.Artifact != saved.Artifact {
				return store.ErrAutoVerificationConflict
			}
			if source.Family != job.Family || (job.Family == "flux2-klein" && !autoFluxCandidatesHaveInput(candidates, saved.Values.Get("input_image"))) { return store.ErrAutoVerificationConflict }
			cipher, err := a.contentCipher.Encrypt(string(canonical))
			if err != nil {
				return err
			}
			first := candidates[0].Input
			params = domain.CreateGenerationBatchParams{PublicID: model.BatchID, UserID: userID, UsernameSnapshot: user.Username, RequestID: model.RequestID, TemplateID: first.TemplateID, WorkflowID: first.PresetID, ModelName: first.ModelName, Mode: domain.GenerationBatchLoraVerification, MaxParallel: 1, LoraVerification: &domain.CreateLoraVerificationParams{TrainingJobID: source.ID, TrainingPublicID: source.PublicID, Family: source.Family, ProfileSHA256: saved.ProfileSHA256, Artifact: saved.Artifact, ModelID: modelID, RequestSHA256: digest, PlanCipher: cipher, Members: members}}
			for i, candidate := range candidates {
				params.Jobs = append(params.Jobs, domain.CreateGenerationBatchJobParams{PublicID: newRequestID(), RequestID: generationBatchChildRequestID(model.RequestID, i+1), CorrelationID: newRequestID(), Position: i + 1, ExperimentValue: members[i].Weight, Prepared: domain.PreparedGenerationJob{InputNames: generationJobInputNames(candidate.Input), TemplateID: candidate.Input.TemplateID, WorkflowID: candidate.Input.PresetID, ModelName: candidate.Input.ModelName, Seed: candidate.Input.Seed, PayloadCipher: candidate.PayloadCipher, Dependencies: generationJobDependencies(candidate.Input, &user), InputCount: generationJobInputCount(candidate.Input)}})
			}
			return nil
		},
		submit: func(ctx context.Context) (string, error) {
			batch, _, err := a.store.CreateGenerationBatch(ctx, params)
			return batch.PublicID, err
		},
	}
	return runAutoBatch(ctx, model.State, model.BatchID, ops)
}
