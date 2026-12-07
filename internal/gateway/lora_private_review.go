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

type privateReviewView struct {
	Assessment      promptassistant.LoraVerificationAssessment `json:"assessment"`
	Description     string                                     `json:"description"`
	PreviewRevision int64                                      `json:"preview_revision"`
	ResultRevision  int64                                      `json:"result_revision"`
	ResultSHA256    string                                     `json:"result_sha256"`
	Approved        bool                                       `json:"approved"`
	Sensitive       bool                                       `json:"sensitive"`
	VisualPending   bool                                       `json:"visual_pending"`
}

type privateReviewLoaded struct {
	View    privateReviewView
	Preview loraPrivatePreviewView
	Binding store.LoraPrivateReview
}

func privateReviewMatches(binding store.LoraPrivateReview, result autoVisionFinalResult, preview loraPrivatePreviewView) bool {
	return result.GenerationJobID == binding.GenerationID && result.MediaID == binding.SourceMediaID && preview.MediaID == binding.PreviewMediaID && preview.Revision == binding.PreviewRevision && preview.SourceSHA256 == binding.SourceSHA256 && preview.MIMEType == binding.PreviewMIME && int64(len(preview.Data)) == binding.PreviewSize && preview.MediaCipherSHA256 == autoHash(binding.PreviewCipher) && preview.Sensitive == binding.Sensitive && preview.VisualPending == binding.VisualPending
}

func (a *App) loadLoraPrivateReview(ctx context.Context, userID int64, trainingID string) (privateReviewLoaded, error) {
	var out privateReviewLoaded
	if a == nil || a.store == nil || a.contentCipher == nil || userID <= 0 {
		return out, store.ErrAutoVerificationInvalid
	}
	binding, err := a.store.LoraPrivateReview(ctx, userID, trainingID)
	if err != nil {
		return out, err
	}
	result, err := a.decodeAutoVisionFinal(userID, binding.VerificationID, binding.InferenceWorkID, store.AutoVerificationFinalization{VerificationID: binding.VerificationID, WorkID: binding.InferenceWorkID, ResultCipher: binding.ResultCipher, ResultSHA256: binding.ResultSHA256})
	if err != nil {
		return out, store.ErrAutoVerificationConflict
	}
	if strings.TrimSpace(result.Assessment.Description) == "" || strings.TrimSpace(result.Assessment.LoraDescription) == "" || len(result.Assessment.Uncertainties) == 0 {
		return out, store.ErrAutoVerificationConflict
	}
	preview, err := a.loadLoraPrivatePreview(ctx, userID, trainingID)
	if err != nil {
		return out, err
	}
	if !privateReviewMatches(binding, result, preview) {
		clear(preview.Data)
		return out, store.ErrAutoVerificationConflict
	}
	out.Binding, out.Preview = binding, preview
	out.View = privateReviewView{Assessment: result.Assessment, Description: preview.Description, PreviewRevision: binding.PreviewRevision, ResultRevision: binding.ResultRevision, ResultSHA256: binding.ResultSHA256, Approved: binding.Approved, Sensitive: preview.Sensitive, VisualPending: preview.VisualPending}
	return out, nil
}

type privateReviewOps struct {
	load            func(context.Context, int64, string) (privateReviewLoaded, error)
	approve         func(context.Context, int64, string, store.LoraPrivateReview) error
	saveDescription func(context.Context, int64, string, store.LoraPrivateReview, string) (int64, error)
	csrf            func(*http.Request) bool
}

func (a *App) savePrivateReviewDescription(ctx context.Context, userID int64, trainingID string, binding store.LoraPrivateReview, description string) (int64, error) {
	if !validPrivateLoraDescription(description) {
		return 0, store.ErrAutoVerificationInvalid
	}
	cipher, err := a.contentCipher.EncryptBytesWithAAD([]byte(description), loraPrivateDescriptionAAD(userID, trainingID))
	if err != nil {
		return 0, err
	}
	return a.store.UpdateLoraPrivateReviewDescription(ctx, userID, trainingID, binding, cipher)
}

// The route is gated by LoraPrivateSelectionEnabled. Approval means private
// owner acceptance of this exact snapshot, not publication or installation.
func (a *App) handleLoraPrivateReview(w http.ResponseWriter, r *http.Request) {
	user := a.currentUser(r)
	if user == nil {
		w.Header().Set("Cache-Control", "private, no-store")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Сеанс завершён."})
		return
	}
	if !a.cfg.LoraPrivateSelectionEnabled {
		w.Header().Set("Cache-Control", "private, no-store")
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Приватный просмотр пока недоступен."})
		return
	}
	serveLoraPrivateReview(w, r, user.ID, privateReviewOps{load: a.loadLoraPrivateReview, approve: a.store.ApproveLoraPrivateReview, saveDescription: a.savePrivateReviewDescription, csrf: a.validCSRF})
}

func serveLoraPrivateReview(w http.ResponseWriter, r *http.Request, userID int64, ops privateReviewOps) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	path := strings.TrimPrefix(r.URL.Path, "/api/lora-training/private-review/")
	parts := strings.Split(path, "/")
	if userID <= 0 || len(parts) < 1 || len(parts) > 2 || !validGenerationRequestID(parts[0]) || r.URL.RawQuery != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректный адрес."})
		return
	}
	action := ""
	if len(parts) == 2 {
		action = parts[1]
	}
	if action != "" && action != "preview" && action != "approve" && action != "description" {
		http.NotFound(w, r)
		return
	}
	if ((action == "approve" || action == "description") && r.Method != http.MethodPost) || ((action != "approve" && action != "description") && r.Method != http.MethodGet) {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Метод не поддерживается."})
		return
	}
	var previewRevision, resultRevision int64
	var resultSHA string
	var description string
	if action == "approve" || action == "description" {
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/x-www-form-urlencoded") || ops.csrf == nil || !ops.csrf(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Проверка безопасности не пройдена."})
			return
		}
		for key, values := range r.PostForm {
			if (key != "csrf" && key != "preview_revision" && key != "result_revision" && key != "result_sha256" && !(action == "description" && key == "description")) || len(values) != 1 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректные параметры."})
				return
			}
		}
		var err error
		previewRevision, err = strconv.ParseInt(r.PostForm.Get("preview_revision"), 10, 64)
		if err != nil || previewRevision < 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректная версия превью."})
			return
		}
		resultRevision, err = strconv.ParseInt(r.PostForm.Get("result_revision"), 10, 64)
		if err != nil || resultRevision < 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректная версия результата."})
			return
		}
		resultSHA = r.PostForm.Get("result_sha256")
		if len(resultSHA) != 64 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректный результат."})
			return
		}
		if action == "description" {
			values, ok := r.PostForm["description"]
			if !ok || len(values) != 1 || !validPrivateLoraDescription(values[0]) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректное описание."})
				return
			}
			description = values[0]
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	loaded, err := ops.load(ctx, userID, parts[0])
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Сохранённый результат недоступен."})
			return
		}
		if errors.Is(err, store.ErrAutoVerificationConflict) || errors.Is(err, errAutoVisionSource) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Результат или превью изменились."})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось загрузить результат."})
		return
	}
	defer clear(loaded.Preview.Data)
	if action == "preview" {
		if loaded.Preview.Sensitive || loaded.Preview.VisualPending {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Предпросмотр недоступен до проверки содержимого."})
			return
		}
		w.Header().Set("Content-Type", loaded.Preview.MIMEType)
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		_, _ = w.Write(loaded.Preview.Data)
		return
	}
	if action == "approve" {
		if loaded.Preview.Sensitive || loaded.Preview.VisualPending {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Превью недоступно для проверки."})
			return
		}
		if previewRevision != loaded.Binding.PreviewRevision || resultRevision != loaded.Binding.ResultRevision || resultSHA != loaded.Binding.ResultSHA256 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Результат или превью изменились. Обновите страницу."})
			return
		}
		if err := ops.approve(ctx, userID, parts[0], loaded.Binding); err != nil {
			if errors.Is(err, store.ErrAutoVerificationConflict) {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "Результат или превью изменились. Обновите страницу."})
				return
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось сохранить решение."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"approved": true, "visibility": "private"})
		return
	}
	if action == "description" {
		if previewRevision != loaded.Binding.PreviewRevision || resultRevision != loaded.Binding.ResultRevision || resultSHA != loaded.Binding.ResultSHA256 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Результат или превью изменились. Обновите страницу."})
			return
		}
		if ops.saveDescription == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Сохранение недоступно."})
			return
		}
		next, err := ops.saveDescription(ctx, userID, parts[0], loaded.Binding, description)
		if errors.Is(err, store.ErrAutoVerificationConflict) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Результат или превью изменились. Обновите страницу."})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось сохранить описание."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": true, "preview_revision": next, "visibility": "private"})
		return
	}
	writeJSON(w, http.StatusOK, loaded.View)
}
