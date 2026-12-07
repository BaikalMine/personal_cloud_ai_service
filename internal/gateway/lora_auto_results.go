package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

type autoResultView struct {
	Model      string `json:"model"`
	Name       string `json:"name,omitempty"`
	State      string `json:"state"`
	Coverage   string `json:"coverage"`
	Reason     string `json:"reason,omitempty"`
	FailureStage string `json:"failure_stage,omitempty"`
	Comparison string `json:"comparison,omitempty"`
	AssessmentState string `json:"assessment_state,omitempty"`
	AssessmentDescription string `json:"assessment_description,omitempty"`
	FaceSimilarity string `json:"face_similarity,omitempty"`
	PromptAdherence string `json:"prompt_adherence,omitempty"`
	ResultRevision int64 `json:"result_revision,omitempty"`
	ResultSHA256 string `json:"result_sha256,omitempty"`
	CanSelect bool `json:"can_select"`
	CanRetry bool `json:"can_retry"`
	PrivatePreview bool `json:"private_preview"`
	PrivatePreviewBlocked bool `json:"private_preview_blocked"`
}

type autoResultCoverage struct {
	Total           int `json:"total"`
	Generated       int `json:"generated"`
	Pending         int `json:"pending"`
	Skipped         int `json:"skipped"`
	BudgetExhausted int `json:"budget_exhausted"`
	Failed          int `json:"failed"`
	Cancelled       int `json:"cancelled"`
	Unavailable     int `json:"unavailable"`
}

// Coverage describes generation availability, not assessment completion.
func summarizeAutoResults(results []autoResultView) (string, autoResultCoverage) {
	counts := autoResultCoverage{Total: len(results)}
	for i := range results {
		switch results[i].State {
		case "available":
			results[i].Coverage = "generated"
			counts.Generated++
		case "pending", "prepared", "unknown", "submitted":
			results[i].Coverage = "pending"
			counts.Pending++
		case "skipped":
			results[i].Coverage = "skipped"
			counts.Skipped++
		case "budget_exhausted":
			results[i].Coverage = "budget_exhausted"
			counts.BudgetExhausted++
		case "failed":
			results[i].Coverage = "failed"
			counts.Failed++
		case "cancelled":
			results[i].Coverage = "cancelled"
			counts.Cancelled++
		default:
			results[i].Coverage = "unavailable"
			counts.Unavailable++
		}
	}
	switch {
	case counts.Total == 0:
		return "empty", counts
	case counts.Pending > 0:
		return "in_progress", counts
	case counts.Generated == counts.Total:
		return "all_generated", counts
	case counts.Generated > 0:
		return "partial", counts
	default:
		return "no_results", counts
	}
}

func autoResultBatchState(batch domain.GenerationBatch) string {
	if batch.ActiveCount > 0 || batch.DraftCount > 0 {
		return "submitted"
	}
	if batch.FailedCount > 0 {
		return "failed"
	}
	if batch.CancelledCount > 0 {
		return "cancelled"
	}
	if batch.TotalCount <= 0 || batch.CompletedCount != batch.TotalCount || batch.ExpiredCount > 0 || batch.MissingCount > 0 {
		return "unavailable"
	}
	return "completed"
}

// Only a matching owner-scoped verification batch can produce a result link.
func autoResultHasBinding(training domain.LoraTrainingJob, plan store.AutoVerificationModelPlan, verification domain.LoraVerification, batch domain.GenerationBatch) bool {
	if training.UserID == nil || training.State != domain.LoraTrainingCompleted || training.Provenance == nil || training.Provenance.Artifact == nil || plan.State != "submitted" || verification.BatchID != batch.ID || verification.BatchPublicID != batch.PublicID || verification.TrainingJobID == nil || *verification.TrainingJobID != training.ID || verification.TrainingPublicID != training.PublicID || verification.ModelID != plan.ModelID || verification.RequestSHA256 != plan.PlanSHA256 || verification.ProfileSHA256 != training.Provenance.ProfileSHA256 || verification.Artifact != *training.Provenance.Artifact || batch.UserID == nil || *batch.UserID != *training.UserID || batch.PublicID != plan.BatchID || batch.RequestID != plan.RequestID || batch.Mode != domain.GenerationBatchLoraVerification || batch.TotalCount != plan.ImageCount {
		return false
	}
	return true
}

func autoResultHasCompletedVariant(verification domain.LoraVerification) bool {
	for _, member := range verification.Members {
		if member.JobID != nil && member.State == "completed" && member.VariantIndex > 0 {
			return true
		}
	}
	return false
}

func autoResultHasLivePreview(verification domain.LoraVerification, views []generationJobView, now int64) bool {
	eligible := map[string]bool{}
	for _, member := range verification.Members {
		if member.JobID != nil && member.State == "completed" && member.VariantIndex > 0 {
			eligible[member.JobPublicID] = true
		}
	}
	for _, view := range views {
		if !eligible[view.JobID] || view.JobState != "completed" {
			continue
		}
		for _, media := range view.Media {
			if media.MediaType == "image" && media.URL != "" && media.ExpiresUnix > now {
				return true
			}
		}
	}
	return false
}

func (a *App) handleLoraAutoResults(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Метод не поддерживается."})
		return
	}
	current := a.currentUser(r)
	if current == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Сеанс завершён."})
		return
	}
	jobID := strings.TrimPrefix(r.URL.Path, "/api/lora-training/auto-results/")
	if !loraDatasetIDPattern.MatchString(jobID) || r.URL.RawQuery != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректный адрес."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	user, err := a.store.UserByID(ctx, current.ID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось загрузить результаты."})
		return
	}
	if user.Disabled || user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) || !taskAccessScope(&user).Training {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Доступ к обучению закрыт."})
		return
	}
	job, err := a.store.LoraTrainingJobByPublicID(ctx, jobID, user.ID, false)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Обучение недоступно."})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось загрузить результаты."})
		return
	}
	if job.State != domain.LoraTrainingCompleted {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Обучение ещё не завершено."})
		return
	}
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, user.ID, jobID)
	if errors.Is(err, sql.ErrNoRows) { writeJSON(w, http.StatusOK, map[string]any{"job_id": jobID, "status": "no_plan", "models": []autoResultView{}, "selection_enabled": false}); return }
	if err != nil { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось загрузить план."}); return }
	if !snapshot.CatalogSHA256.Valid || !snapshot.CatalogCount.Valid { writeJSON(w, http.StatusOK, map[string]any{"job_id": jobID, "status": "preparing", "models": []autoResultView{}, "selection_enabled": false}); return }
	plain, err := a.contentCipher.DecryptBytesWithAAD(snapshot.CatalogCipher, autoCatalogAAD(user.ID, jobID))
	if err != nil { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить каталог моделей."}); return }
	defer clear(plain)
	if autoHash(plain) != snapshot.CatalogSHA256.String { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить каталог моделей."}); return }
	var catalog []autoPlannerModel
	if json.Unmarshal(plain, &catalog) != nil || int64(len(catalog)) != snapshot.CatalogCount.Int64 { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Каталог моделей неполон."}); return }
	var cancelled map[string]bool
	var scheduled map[string]store.LoraAutoBudgetSlot
	if job.Family == "flux2-klein" {
		cancelled, err = a.autoCancelledModels(ctx, user.ID, jobID, snapshot.CatalogSHA256.String, catalog)
		if err != nil { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить отменённые проверки."}); return }
		scheduled, err = a.readAutoFluxSchedule(ctx, user.ID, jobID, snapshot, catalog)
		if err != nil { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить бюджет моделей."}); return }
	}
	plans, err := a.store.ListAutoVerificationModelPlans(ctx, user.ID, jobID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось загрузить результаты."})
		return
	}
	byID := make(map[string]store.AutoVerificationModelPlan, len(plans))
	for _, plan := range plans { if _, ok := byID[plan.ModelID]; ok { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Каталог моделей неоднозначен."}); return }; byID[plan.ModelID] = plan }
	results := make([]autoResultView, 0, len(catalog)); seen := map[string]bool{}
	var privateModel string
	var privateBlocked bool
	if a.cfg.LoraPrivateSelectionEnabled {
		private, privateErr := a.loadLoraPrivateReview(ctx, user.ID, jobID)
		if privateErr == nil { privateModel = private.Binding.ModelID; privateBlocked = private.Preview.Sensitive || private.Preview.VisualPending; clear(private.Preview.Data)
		} else if !errors.Is(privateErr, sql.ErrNoRows) { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить сохранённое превью."}); return }
	}
	for _, entry := range catalog {
		if entry.ID == "" || seen[entry.ID] || (entry.State != "eligible" && entry.State != "skipped") { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Каталог моделей неоднозначен."}); return }
		seen[entry.ID] = true
		item := autoResultView{Model: entry.ID, Name: entry.Name, State: "pending"}
		if privateModel == entry.ID { item.PrivatePreview, item.PrivatePreviewBlocked = !privateBlocked, privateBlocked }
		plan, exists := byID[entry.ID]
		if entry.State == "skipped" { if exists { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Состояние модели противоречиво."}); return }; item.State, item.Reason = "skipped", entry.Reason; results = append(results, item); continue }
		if !exists {
			if cancelled[entry.ID] { item.State, item.Reason = "cancelled", "Отменено до загрузки референса." } else if slot, ok := scheduled[entry.ID]; ok {
				switch slot.State {
				case "failed": item.State, item.Reason, item.FailureStage, item.CanRetry = "failed", "Не удалось подготовить референс для модели.", "input_preparation", a.cfg.LoraAutoBatchWorkerEnabled
				case "budget_exhausted": item.State, item.Reason = "budget_exhausted", "budget_exhausted"
				}
			}
			results = append(results, item); continue
		}
		if cancelled[entry.ID] { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Состояние модели противоречиво."}); return }
		if slot, ok := scheduled[entry.ID]; ok && slot.State != "reserved" { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Состояние модели противоречиво."}); return }
		item.State, item.Reason = plan.State, plan.Reason
		if plan.State == "submitted" {
			item.State = "unavailable"
			verification, vErr := a.store.LoraVerificationByBatch(ctx, user.ID, plan.BatchID)
			batch, bErr := a.store.GenerationBatchByPublicID(ctx, user.ID, plan.BatchID)
			if vErr != nil && !errors.Is(vErr, sql.ErrNoRows) || bErr != nil && !errors.Is(bErr, sql.ErrNoRows) {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить результаты."})
				return
			}
			if vErr == nil && bErr == nil && autoResultHasBinding(job, plan, verification, batch) {
				if batch.FailedCount > 0 { item.Reason = "Часть генераций завершилась с ошибкой." }
				batchState := autoResultBatchState(batch)
				if batchState != "completed" { item.State = batchState }
				if batchState == "completed" && autoResultHasCompletedVariant(verification) {
					jobs, err := a.store.GenerationBatchJobs(ctx, user.ID, batch.ID)
					if err != nil {
						writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить изображения."})
						return
					}
					views, err := a.generationJobViews(ctx, jobs, user.ID)
					if err != nil {
						writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить изображения."})
						return
					}
					if autoResultHasLivePreview(verification, views, time.Now().UnixMilli()) {
						item.State, item.Comparison = "available", "/generate?lora_comparison="+url.QueryEscape(plan.BatchID)
					}
				}
			}
			evaluation, evaluationErr := a.store.AutoVerification(ctx, user.ID, jobID, plan.ModelID)
			if evaluationErr == nil { item.AssessmentState = evaluation.State } else if !errors.Is(evaluationErr, sql.ErrNoRows) { item.AssessmentState = "unavailable" }
			if a.cfg.LoraPrivateSelectionEnabled && item.State == "available" && item.AssessmentState == "needs_review" {
				assessment, assessmentErr := a.loadLoraSelectableAssessment(ctx, user.ID, jobID, plan.ModelID)
				if assessmentErr == nil { item.AssessmentDescription, item.ResultRevision, item.ResultSHA256, item.CanSelect = assessment.Assessment.LoraDescription, assessment.Source.Revision, assessment.Source.ResultSHA256, true
					item.FaceSimilarity, item.PromptAdherence = assessment.Assessment.FaceSimilarity, assessment.Assessment.PromptAdherence
				} else if errors.Is(assessmentErr, errLoraPrivatePreviewSource) { item.AssessmentState = "blocked"
				} else { item.AssessmentState = "unavailable" }
			}
		}
		if privateModel != "" && privateModel != entry.ID && item.CanSelect { item.CanSelect = false; item.Reason = "Другое превью уже сохранено; заменить его пока нельзя." }
		results = append(results, item)
	}
	for id := range byID { if !seen[id] { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "План модели отсутствует в каталоге."}); return } }
	status, coverage := summarizeAutoResults(results)
	writeJSON(w, http.StatusOK, map[string]any{"job_id": jobID, "status": status, "coverage": coverage, "models": results, "selection_enabled": a.cfg.LoraPrivateSelectionEnabled})
}
