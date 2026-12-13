package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"ai-access-gateway/internal/store"
)

func (a *App) readAutoFluxSchedule(ctx context.Context, userID int64, jobID string, snapshot store.AutoVerificationPlanSnapshot, items []autoPlannerModel) (map[string]store.LoraAutoBudgetSlot, error) {
	if !snapshot.CatalogSHA256.Valid {
		return nil, store.ErrAutoVerificationConflict
	}
	slots, err := a.store.ListLoraAutoBudgetSchedule(ctx, userID, jobID, snapshot.CatalogSHA256.String, snapshot.CatalogCipher)
	if err != nil || len(slots) == 0 {
		return nil, err
	}
	out := make(map[string]store.LoraAutoBudgetSlot, len(slots))
	index := 0
	for _, item := range items {
		if item.State != "eligible" || item.Values.Get("input_image") == "" {
			continue
		}
		if index >= len(slots) {
			return nil, store.ErrAutoVerificationConflict
		}
		slot := slots[index]
		index++
		plan, digest, err := loraVerificationRequest(item.Values)
		if err != nil {
			return nil, store.ErrAutoVerificationConflict
		}
		members, err := plan.Members()
		if err != nil {
			return nil, store.ErrAutoVerificationConflict
		}
		requestID, batchID := autoPlannerIDs(jobID, item.ID)
		if slot.ModelID != item.ID || slot.RequestID != requestID || slot.BatchID != batchID || slot.RequestSHA256 != digest || slot.ImageCount != len(members) || item.Values.Get("client_request_id") != requestID || item.Values.Get("model") != item.ID || item.Values.Get("lora_verification_source") != jobID {
			return nil, store.ErrAutoVerificationConflict
		}
		if slot.Allocated && !((slot.State == "reserved" && slot.Reason == "") || (slot.State == "failed" && slot.Reason == "input_preparation_failed")) || !slot.Allocated && (slot.State != "budget_exhausted" || slot.Reason != "") {
			return nil, store.ErrAutoVerificationConflict
		}
		out[item.ID] = slot
	}
	if index != len(slots) {
		return nil, store.ErrAutoVerificationConflict
	}
	return out, nil
}

func (a *App) handleAutoFluxRetry(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Метод не поддерживается."})
		return
	}
	user := a.currentUser(r)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Сеанс завершён."})
		return
	}
	if !a.cfg.LoraAutoBatchWorkerEnabled {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Повтор пока недоступен."})
		return
	}
	jobID := strings.TrimPrefix(r.URL.Path, "/api/lora-training/auto-retry/")
	if !validGenerationRequestID(jobID) || r.URL.RawQuery != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректный адрес."})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/x-www-form-urlencoded") || !a.validCSRF(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Проверка безопасности не пройдена."})
		return
	}
	for key, values := range r.PostForm {
		if (key != "csrf" && key != "model") || len(values) != 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректные параметры."})
			return
		}
	}
	modelID := r.PostForm.Get("model")
	if modelID == "" || len(modelID) > 3000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректная модель."})
		return
	}
	ctx := r.Context()
	job, err := a.store.LoraTrainingJobByPublicID(ctx, jobID, user.ID, false)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Обучение недоступно."})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить обучение."})
		return
	}
	if job.Family != "flux2-klein" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Повтор недоступен."})
		return
	}
	snapshot, err := a.store.AutoVerificationPlanSnapshot(ctx, user.ID, jobID)
	if err != nil || !snapshot.CatalogSHA256.Valid || !snapshot.CatalogCount.Valid {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "План недоступен."})
		return
	}
	plain, err := a.contentCipher.DecryptBytesWithAAD(snapshot.CatalogCipher, autoCatalogAAD(user.ID, jobID))
	defer clear(plain)
	var catalog []autoPlannerModel
	if err != nil || autoHash(plain) != snapshot.CatalogSHA256.String || json.Unmarshal(plain, &catalog) != nil || int64(len(catalog)) != snapshot.CatalogCount.Int64 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "План недоступен."})
		return
	}
	slots, err := a.readAutoFluxSchedule(ctx, user.ID, jobID, snapshot, catalog)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "План недоступен."})
		return
	}
	slot, ok := slots[modelID]
	if !ok || (slot.State != "failed" && slot.State != "reserved") {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Повтор этой проверки недоступен."})
		return
	}
	changed, err := a.store.SetLoraAutoBudgetSlotFailure(ctx, user.ID, jobID, modelID, true)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Повтор недоступен: состояние изменилось или результат не подтверждён."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accepted": true, "state": "pending", "already_requested": !changed})
}
