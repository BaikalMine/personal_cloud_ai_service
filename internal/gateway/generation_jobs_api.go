package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ai-access-gateway/internal/domain"
)

type generationJobView struct {
	Operation       string                `json:"operation,omitempty"`
	Postprocess     *postprocessView      `json:"postprocess,omitempty"`
	JobID           string                `json:"job_id"`
	RequestID       string                `json:"request_id"`
	CorrelationID   string                `json:"correlation_id"`
	PromptID        string                `json:"prompt_id,omitempty"`
	State           string                `json:"state"`
	JobState        string                `json:"job_state"`
	Message         string                `json:"message"`
	ErrorCode       string                `json:"error_code,omitempty"`
	TemplateID      string                `json:"template_id"`
	WorkflowID      string                `json:"workflow_id"`
	ModelName       string                `json:"model_name"`
	Seed            int64                 `json:"seed"`
	Attempt         int                   `json:"attempt"`
	InputCount      int                   `json:"input_count"`
	BatchID         string                `json:"batch_id,omitempty"`
	BatchPosition   int                   `json:"batch_position,omitempty"`
	ExperimentValue string                `json:"experiment_value,omitempty"`
	Prompt          string                `json:"prompt,omitempty"`
	Cancellable     bool                  `json:"cancellable"`
	Retryable       bool                  `json:"retryable"`
	CreatedAt       time.Time             `json:"created_at"`
	UpdatedAt       time.Time             `json:"updated_at"`
	FinishedAt      *time.Time            `json:"finished_at,omitempty"`
	ExpiresAt       *time.Time            `json:"expires_at,omitempty"`
	DurationSeconds int64                 `json:"duration_seconds"`
	Elapsed         *generationElapsed    `json:"elapsed,omitempty"`
	Media           []generationMediaView `json:"media"`
	Preview         *taskPreviewView      `json:"preview,omitempty"`
}

type generationJobTransitionView struct {
	State         string    `json:"state"`
	Message       string    `json:"message"`
	ErrorCode     string    `json:"error_code,omitempty"`
	Attempt       int       `json:"attempt"`
	DurationMS    int64     `json:"duration_ms"`
	CorrelationID string    `json:"correlation_id"`
	CreatedAt     time.Time `json:"created_at"`
}

func (a *App) generationJobView(job domain.GenerationJob) generationJobView {
	// This adapter is kept pure enough for rendering tests; database-backed
	// media is attached by generationJobViews below.
	now := time.Now()
	end := now
	if job.FinishedAt != nil {
		end = *job.FinishedAt
	}
	duration := int64(end.Sub(job.CreatedAt).Seconds())
	if duration < 0 {
		duration = 0
	}
	view := generationJobView{
		JobID: job.PublicID, RequestID: job.RequestID, CorrelationID: job.CorrelationID, PromptID: job.PromptID,
		State: generationJobClientState(job), JobState: string(job.State), Message: job.StatusMessage,
		ErrorCode: job.ErrorCode, TemplateID: job.TemplateID, WorkflowID: job.WorkflowID,
		ModelName: job.ModelName, Seed: job.Seed, Attempt: job.Attempt, InputCount: job.InputCount,
		BatchPosition: job.BatchPosition, ExperimentValue: job.ExperimentValue,
		Cancellable: job.State.Cancellable() && job.CancellationRequestedAt == nil,
		Retryable:   job.State.Terminal() && len(job.PayloadCipher) > 0,
		CreatedAt:   job.CreatedAt, UpdatedAt: job.UpdatedAt, FinishedAt: job.FinishedAt,
		DurationSeconds: duration, Elapsed: generationJobElapsed(job, now), Media: []generationMediaView{},
	}
	if job.State.Terminal() {
		boundary := job.CreatedAt
		if job.FinishedAt != nil {
			boundary = *job.FinishedAt
		}
		expires := boundary.Add(a.retentionPolicy().GenerationHistory)
		view.ExpiresAt = &expires
	}
	if isPostprocessJob(job) {
		view.Operation = "postprocess"
		view.Retryable = false
	} else if len(job.PayloadCipher) > 0 {
		if payload, err := a.decodeGenerationSavedPayload(job.PayloadCipher); err == nil {
			view.Prompt = strings.TrimSpace(payload.Values["positive_prompt"])
		} else {
			view.Retryable = false
		}
	}
	return view
}

func (a *App) generationJobViews(ctx context.Context, jobs []domain.GenerationJob, userID int64) ([]generationJobView, error) {
	promptIDs := make([]string, 0, len(jobs))
	publicIDs := make([]string, 0, len(jobs))
	for _, job := range jobs {
		publicIDs = append(publicIDs, job.PublicID)
		if job.PromptID != "" {
			promptIDs = append(promptIDs, job.PromptID)
		}
	}
	mediaByPrompt, err := a.store.ListGenerationMediaForPrompts(ctx, userID, promptIDs)
	if err != nil {
		return nil, err
	}
	previews, err := a.store.GenerationTaskPreviews(ctx, userID, publicIDs)
	if err != nil {
		return nil, err
	}
	var unarchivedJobs []string
	for _, job := range jobs {
		if job.State == domain.GenerationJobCompleted && len(mediaByPrompt[job.PromptID]) == 0 {
			unarchivedJobs = append(unarchivedJobs, job.PublicID)
		}
	}
	retainedVideos, err := a.store.RetainedGenerationVideos(ctx, userID, unarchivedJobs)
	if err != nil {
		return nil, err
	}
	views := make([]generationJobView, 0, len(jobs))
	for _, job := range jobs {
		view := a.generationJobView(job)
		if task, ok := previews[job.PublicID]; ok {
			view.Preview = makeTaskView(task).Preview
		}
		if isPostprocessJob(job) {
			view.Postprocess, err = a.postprocessJobView(ctx, job)
			if err != nil {
				return nil, err
			}
		}
		if job.PromptID != "" {
			for _, item := range mediaByPrompt[job.PromptID] {
				view.Media = append(view.Media, generationMediaView{
					ID: item.ID, URL: "/generate/library/" + strconv.FormatInt(item.ID, 10),
					Filename: item.Filename, MediaType: item.MediaType, ExpiresUnix: item.ExpiresAt.UnixMilli(),
					Sensitive: item.Sensitive || item.VisualPending,
				})
			}
		}
		for _, output := range retainedVideos[job.PublicID] {
			query := url.Values{
				"filename": {output.Filename}, "subfolder": {output.Subfolder},
				"type": {output.StorageType}, "media_type": {output.MediaType},
			}
			view.Media = append(view.Media, generationMediaView{
				URL: "/generate/output?" + query.Encode(), Filename: output.Filename,
				MediaType: output.MediaType, ExpiresUnix: output.ExpiresAt.UnixMilli(),
				Sensitive: true,
			})
		}
		views = append(views, view)
	}
	return views, nil
}

func (a *App) loadGenerationJobViews(r *http.Request) ([]generationJobView, int64, error) {
	user := a.currentUser(r)
	// A change during these reads must still invalidate the returned cursor.
	revision, err := a.store.TaskRevision(r.Context(), user.ID)
	if err != nil {
		return nil, 0, err
	}
	jobs, err := a.store.ListGenerationJobs(r.Context(), user.ID, 60, time.Now().Add(-a.retentionPolicy().GenerationHistory))
	if err != nil {
		return nil, 0, err
	}
	views, err := a.generationJobViews(r.Context(), jobs, user.ID)
	if err != nil {
		return nil, 0, err
	}
	return views, revision, nil
}

func (a *App) handleGenerationJobs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	views, revision, err := a.loadGenerationJobViews(r)
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить задания генерации")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": views, "revision": revision})
}

func (a *App) handleGenerationJobDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	user := a.currentUser(r)
	job, err := a.store.GenerationJobByPublicID(r.Context(), user.ID, strings.TrimSpace(r.URL.Query().Get("job_id")))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить задание")
		return
	}
	transitions, err := a.store.GenerationJobTransitions(r.Context(), job.ID, user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить этапы задания")
		return
	}
	items := make([]generationJobTransitionView, 0, len(transitions))
	for _, transition := range transitions {
		items = append(items, generationJobTransitionView{
			State: string(transition.ToState), Message: transition.Message, ErrorCode: transition.ErrorCode,
			Attempt: transition.Attempt, DurationMS: transition.DurationMS, CorrelationID: transition.CorrelationID, CreatedAt: transition.CreatedAt,
		})
	}
	views, err := a.generationJobViews(r.Context(), []domain.GenerationJob{job}, user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить результат задания")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": views[0], "transitions": items})
}

func (a *App) handleGenerationJobEvents(w http.ResponseWriter, r *http.Request) {
	a.serveLiveEvents(w, r, "jobs", writeGenerationJobRevisionEvent)
}

func writeGenerationJobRevisionEvent(w io.Writer, event string, revision int64) error {
	_, err := fmt.Fprintf(w, "event: %s\ndata: %d\n\n", event, revision)
	return err
}

func (a *App) handleGenerationJobCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxGenerationRequest)
	if !a.validCSRF(r) {
		writeGenerationError(w, http.StatusForbidden, "проверка безопасности не пройдена")
		return
	}
	user := a.currentUser(r)
	job, err := a.store.GenerationJobByPublicID(r.Context(), user.ID, strings.TrimSpace(r.Form.Get("job_id")))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить задание")
		return
	}
	jobCtx := generationJobTraceContext(r.Context(), job)
	if job.State.Terminal() {
		writeJSON(w, http.StatusOK, map[string]any{"job": a.generationJobView(job), "cancelled": job.State == domain.GenerationJobCancelled})
		return
	}
	job, _, err = a.store.RequestGenerationJobCancellation(jobCtx, job.ID, user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusConflict, "это задание уже нельзя отменить")
		return
	}
	job, cancelled, err := a.continueGenerationJobCancellation(jobCtx, job)
	if err != nil {
		if errors.Is(err, errGenerationCancellationNotSent) {
			if cleared, _, clearErr := a.store.ClearGenerationJobCancellation(jobCtx, job.ID, user.ID, "Генерация продолжается"); clearErr == nil {
				job = cleared
			}
		}
		writeGenerationError(w, http.StatusBadGateway, "не удалось отменить задание: "+err.Error())
		return
	}
	if cancelled {
		a.audit(jobCtx, &user.ID, "quick_generation_cancelled", "comfyui", nil, a.clientIP(r), r.UserAgent(), map[string]any{"prompt_id": job.PromptID, "job_id": job.PublicID})
	}
	status := http.StatusAccepted
	if job.State.Terminal() {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"job": a.generationJobView(job), "cancelled": cancelled})
}

func (a *App) handleGenerationJobRetry(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxGenerationRequest)
	if !a.validCSRF(r) {
		writeGenerationError(w, http.StatusForbidden, "проверка безопасности не пройдена")
		return
	}
	user := a.currentUser(r)
	job, err := a.store.GenerationJobByPublicID(r.Context(), user.ID, strings.TrimSpace(r.Form.Get("job_id")))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить задание")
		return
	}
	if !job.State.Terminal() {
		writeGenerationError(w, http.StatusConflict, "сначала дождитесь завершения или отмените это задание")
		return
	}
	if len(job.PayloadCipher) == 0 {
		writeGenerationError(w, http.StatusGone, "параметры этого задания больше недоступны")
		return
	}
	payload, err := a.decodeGenerationSavedPayload(job.PayloadCipher)
	if err != nil {
		writeGenerationError(w, http.StatusGone, "не удалось восстановить параметры этого задания")
		return
	}
	if !user.CanUseQuickGenerationType(job.TemplateID) || isPostprocessJob(job) {
		writeGenerationError(w, http.StatusForbidden, "редактирование этой генерации недоступно")
		return
	}
	delete(payload.Values, "client_request_id")
	delete(payload.Values, "csrf")
	if job.Seed >= 0 {
		payload.Values["seed"] = strconv.FormatInt(job.Seed, 10)
	}
	assets, missing, err := a.generationJobSourceAssets(r.Context(), user.ID, payload.Values)
	if err != nil {
		writeGenerationError(w, http.StatusServiceUnavailable, "не удалось проверить исходные материалы; повторите загрузку параметров")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"parent_job_id": job.PublicID, "values": payload.Values,
		"assets": assets, "requires_inputs": missing,
	})
}
