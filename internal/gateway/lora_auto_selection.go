package gateway

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-access-gateway/internal/promptassistant"
	"ai-access-gateway/internal/store"
)

type loraSelectableAssessment struct {
	Source store.LoraAutoAssessment
	Assessment promptassistant.LoraVerificationAssessment
}

func validLoraSelectableAssessment(source store.LoraAutoAssessment, result autoVisionFinalResult) bool {
	return result.Version == 1 && result.Status == "needs_review" && result.Assessment.Status == "needs_review" && result.GenerationJobID == source.GenerationID && result.MediaID == source.MediaID && strings.TrimSpace(result.Assessment.LoraDescription) != "" && strings.TrimSpace(result.Assessment.Description) != "" && len(result.Assessment.Uncertainties) > 0 && validPrivateLoraDescription(result.Assessment.LoraDescription)
}

func (a *App) loadLoraSelectableAssessment(ctx context.Context, userID int64, jobID, modelID string) (loraSelectableAssessment, error) {
	var out loraSelectableAssessment
	source, err := a.store.LoraAutoAssessmentForSelection(ctx, userID, jobID, modelID)
	if err != nil { return out, err }
	if source.Sensitive || source.VisualPending { return out, errLoraPrivatePreviewSource }
	result, err := a.decodeAutoVisionFinal(userID, source.VerificationID, source.WorkID, store.AutoVerificationFinalization{VerificationID: source.VerificationID, WorkID: source.WorkID, ResultCipher: source.ResultCipher, ResultSHA256: source.ResultSHA256})
	if err != nil || !validLoraSelectableAssessment(source, result) { return out, store.ErrAutoVerificationConflict }
	out.Source, out.Assessment = source, result.Assessment
	return out, nil
}

func (a *App) handleLoraAutoSelection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost { w.Header().Set("Allow", "POST"); writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Метод не поддерживается."}); return }
	user := a.currentUser(r)
	if user == nil { writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Сеанс завершён."}); return }
	if !a.cfg.LoraPrivateSelectionEnabled { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Сохранение пока недоступно."}); return }
	jobID := strings.TrimPrefix(r.URL.Path, "/api/lora-training/auto-select/")
	if !validGenerationRequestID(jobID) || r.URL.RawQuery != "" { writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректный адрес."}); return }
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/x-www-form-urlencoded") || !a.validCSRF(r) { writeJSON(w, http.StatusForbidden, map[string]string{"error": "Проверка безопасности не пройдена."}); return }
	for key, values := range r.PostForm { if (key != "csrf" && key != "model" && key != "result_revision" && key != "result_sha256") || len(values) != 1 { writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректные параметры."}); return } }
	modelID := r.PostForm.Get("model")
	revision, err := strconv.ParseInt(r.PostForm.Get("result_revision"), 10, 64)
	digest := r.PostForm.Get("result_sha256")
	if err != nil || revision < 0 || strings.TrimSpace(modelID) == "" || len(modelID) > 12000 || len(digest) != 64 { writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректные параметры."}); return }
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second); defer cancel()
	// A successful earlier copy survives expiration of the generation output.
	// Replays must match its still-authenticated finalized assessment exactly.
	existing, existingErr := a.loadLoraPrivateReview(ctx, user.ID, jobID)
	if existingErr == nil {
		defer clear(existing.Preview.Data)
		if existing.Preview.Sensitive || existing.Preview.VisualPending || existing.Binding.ModelID != modelID || existing.Binding.ResultRevision != revision || existing.Binding.ResultSHA256 != digest {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Сохранено другое превью или оценка изменилась."}); return
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": true, "created": false, "visibility": "private"}); return
	}
	if !errors.Is(existingErr, sql.ErrNoRows) { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить сохранённое превью."}); return }
	assessment, err := a.loadLoraSelectableAssessment(ctx, user.ID, jobID, modelID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) { writeJSON(w, http.StatusNotFound, map[string]string{"error": "Оценка или изображение недоступны."}); return }
		if errors.Is(err, store.ErrAutoVerificationConflict) || errors.Is(err, errLoraPrivatePreviewSource) { writeJSON(w, http.StatusConflict, map[string]string{"error": "Оценка или изображение недоступны для выбора."}); return }
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить оценку."}); return
	}
	if assessment.Source.Revision != revision || assessment.Source.ResultSHA256 != digest { writeJSON(w, http.StatusConflict, map[string]string{"error": "Оценка изменилась. Обновите результаты."}); return }
	descriptionCipher, err := a.contentCipher.EncryptBytesWithAAD([]byte(assessment.Assessment.LoraDescription), loraPrivateDescriptionAAD(user.ID, jobID))
	if err != nil { writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось сохранить описание."}); return }
	evidence := &store.LoraPrivatePreviewAssessment{VerificationID: assessment.Source.VerificationID, Revision: assessment.Source.Revision, WorkID: assessment.Source.WorkID, ResultSHA256: assessment.Source.ResultSHA256, ResultCipher: assessment.Source.ResultCipher, DescriptionCipher: descriptionCipher}
	_, created, err := a.saveLoraPrivatePreviewWithAssessment(ctx, user.ID, jobID, modelID, assessment.Source.BatchID, assessment.Source.GenerationID, assessment.Source.MediaID, evidence)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, store.ErrAutoVerificationConflict) || errors.Is(err, errLoraPrivatePreviewSource) { writeJSON(w, http.StatusConflict, map[string]string{"error": "Результат изменился или другое превью уже сохранено."}); return }
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось сохранить превью."}); return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "created": created, "visibility": "private"})
}
