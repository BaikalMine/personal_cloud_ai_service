package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/promptassistant"
)

const maxGenerationRecipePayload = 256 << 10

type generationSavedPayload struct {
	Version        int                         `json:"version"`
	Values         map[string]string           `json:"values"`
	ExecutionInput *generationForm             `json:"execution_input,omitempty"`
	Repeat         *generationRepeatConstraint `json:"repeat,omitempty"`
}

type generationRecipeView struct {
	ID         int64             `json:"id"`
	Name       string            `json:"name"`
	TemplateID string            `json:"template_id"`
	WorkflowID string            `json:"workflow_id"`
	Values     map[string]string `json:"values"`
	UpdatedAt  time.Time         `json:"updated_at"`
}

type generationVariantView struct {
	Operation       string                `json:"operation,omitempty"`
	Postprocess     *postprocessView      `json:"postprocess,omitempty"`
	ID              int64                 `json:"id"`
	JobID           string                `json:"job_id,omitempty"`
	RequestID       string                `json:"request_id,omitempty"`
	ParentJobID     *int64                `json:"parent_job_id,omitempty"`
	PromptID        string                `json:"prompt_id"`
	TemplateID      string                `json:"template_id"`
	WorkflowID      string                `json:"workflow_id"`
	ModelName       string                `json:"model_name"`
	Seed            int64                 `json:"seed"`
	State           string                `json:"state"`
	Values          map[string]string     `json:"values"`
	CreatedAt       time.Time             `json:"created_at"`
	FinishedAt      *time.Time            `json:"finished_at,omitempty"`
	DurationSeconds int64                 `json:"duration_seconds"`
	ErrorMessage    string                `json:"error_message,omitempty"`
	Media           []generationMediaView `json:"media"`
}

func (a *App) registerGenerationCompanionRoutes(mux *http.ServeMux, quick func(http.Handler) http.Handler) {
	a.registerGenerationDraftRoutes(mux, quick)
	mux.Handle("/generate/library/collections/context", quick(http.HandlerFunc(a.handleGenerationCollectionContext)))
	a.registerPostprocessQuoteRoutes(mux, quick)
	mux.Handle("/generate/preflight", quick(http.HandlerFunc(a.handleGenerationPreflight)))
	mux.Handle("/generate/preview/video", quick(http.HandlerFunc(a.handleGenerationVideoPreview)))
	mux.Handle("/generate/recipes", quick(http.HandlerFunc(a.handleGenerationRecipes)))
	mux.Handle("/generate/recipes/delete", quick(http.HandlerFunc(a.handleDeleteGenerationRecipe)))
	mux.Handle("/generate/variants", quick(http.HandlerFunc(a.handleGenerationVariants)))
}

func (a *App) handleGenerationPreflight(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxGenerationRequest)
	if !a.validCSRF(r) {
		writeGenerationError(w, http.StatusForbidden, "проверка безопасности не пройдена")
		return
	}
	input, err := parseGenerationForm(r)
	if err == nil && r.Form.Get("batch_enabled") == "true" && r.Form.Get("batch_mode") == string(generationBatchCharacterDataset) {
		if accessErr := a.requireCharacterDatasetAccess(r.Context(), a.currentUser(r)); accessErr != nil {
			writeCharacterDatasetAccessError(w, accessErr)
			return
		}
		var spec generationBatchSpec
		spec, err = parseGenerationBatchSpec(r.Form)
		if err == nil {
			err = prepareCharacterDatasetBase(&input, spec)
		}
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "checks": []map[string]string{{"level": "error", "label": "Параметры", "message": err.Error()}}, "recovery_profile": "balanced", "recovery_label": "Вернуть безопасный профиль"})
		return
	}
	preparation, err := a.prepareGeneration(r.Context(), a.currentUser(r), input, false)
	if err != nil {
		var relayLimit miniMaxV12RelayLimitError
		if errors.As(err, &relayLimit) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "checks": []map[string]string{{"level": "error", "label": "Апскейл RelayVSR", "message": relayLimit.Error()}}})
			return
		}
		var compatibilityErr *workflowCompatibilityError
		if errors.As(err, &compatibilityErr) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "checks": compatibilityErr.Issues})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "checks": []map[string]string{{"level": "error", "label": "Готовность workflow", "message": err.Error()}}, "recovery_profile": "balanced", "recovery_label": "Вернуть безопасный профиль"})
		return
	}
	checks := []map[string]string{
		{"level": "ok", "label": "Модель", "message": preparation.Model.DisplayName + " доступна"},
		{"level": "ok", "label": "Workflow и LoRA", "message": fmt.Sprintf("проверено %d узлов итогового графа, их входы и соединения", len(preparation.Prompt))},
		{"level": "ok", "label": "Параметры", "message": "обязательные поля, типы, диапазоны и доступные значения сверены со схемой ComfyUI"},
	}
	if prepared := preparation.Input; prepared.VideoV12Post {
		checks = append(checks, map[string]string{
			"level": "ok", "label": "Апскейл RelayVSR",
			"message": fmt.Sprintf("%d×%d → %d×%d", prepared.Width, prepared.Height, prepared.Width*2, prepared.Height*2),
		})
	}
	if prepared := preparation.Input; prepared.VideoV12Detailer {
		width, height := prepared.Width, prepared.Height
		frames := prepared.VideoDurationSeconds * miniMaxH3VideoFPS
		if prepared.isAIHub() {
			width, height = aiHubBaseDimensions(prepared)
			frames = aiHubDetailerFrames(prepared)
		} else if prepared.usesMiniMaxDetailerReferenceMotion() {
			frames = prepared.VideoReferenceOutputFrames
		}
		quality := prepared.miniMaxDetailerQuality()
		outW, outH := miniMaxDetailerOutputSize(width, height, quality)
		checks = append(checks, map[string]string{
			"level": "ok", "label": "Detailer",
			"message": fmt.Sprintf("%d×%d → %d×%d · %d кадр. на втором проходе", width, height, outW, outH, frames),
		})
		if prepared.VideoRIFEEnabled || prepared.AIHubFGEnabled {
			checks = append(checks, map[string]string{"level": "ok", "label": "Плавность движения", "message": "Дополнительные кадры создаются после Detailer."})
		}
		if quality == 1440 {
			checks = append(checks, map[string]string{
				"level": "warning", "label": "Detailer 1440p · Experimental",
				"message": "Рендер может занять значительно больше времени и завершиться ошибкой при нехватке VRAM или ОЗУ. Для стабильной работы выберите 1080p или 720p.",
			})
		}
	}
	schemaCheck := map[string]string{"level": "ok", "label": "Каталог нод", "message": preparation.ObjectInfo.sourceLabel() + "; версия схемы " + shortFingerprint(preparation.ObjectInfo.Fingerprint)}
	if preparation.ObjectInfo.Source == comfyObjectInfoLastKnownGood {
		schemaCheck["level"] = "warning"
		schemaCheck["message"] = fmt.Sprintf("используется последний рабочий каталог от %s; версия %s", preparation.ObjectInfo.FetchedAt.Local().Format("02.01.2006 15:04"), shortFingerprint(preparation.ObjectInfo.Fingerprint))
		if preparation.ObjectInfo.LastError != "" {
			schemaCheck["message"] += ". Новая проверка недоступна: " + preparation.ObjectInfo.LastError
		}
	}
	checks = append(checks, schemaCheck)
	if input.Seed < 0 {
		checks = append(checks, map[string]string{"level": "info", "label": "Seed", "message": "будет выбран новый случайный seed при запуске"})
	} else {
		checks = append(checks, map[string]string{"level": "info", "label": "Seed", "message": "будет использован seed " + strconv.FormatInt(input.Seed, 10)})
	}
	if report, reportErr := a.generationVRAMReport(r.Context(), preparation.Model.Family); reportErr == nil {
		checks = append(checks, report)
	} else {
		checks = append(checks, map[string]string{"level": "info", "label": "VRAM", "message": "ComfyUI не отдал текущую статистику VRAM; окончательную загрузку проверит сам ComfyUI"})
	}
	queue, _ := a.generationQueueOverview(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "checks": checks, "queue": queue})
}

func (a *App) generationVRAMReport(ctx context.Context, family string) (map[string]string, error) {
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/system_stats")
	endpoint.RawQuery = ""
	requestCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), http.NoBody)
	if err != nil {
		return nil, err
	}
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		req.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	response, err := (&http.Client{Timeout: 4 * time.Second, CheckRedirect: rejectUpstreamRedirect}).Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("system_stats returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 512<<10))
	if err != nil {
		return nil, err
	}
	var stats struct {
		Devices []struct {
			VRAMTotal float64 `json:"vram_total"`
			VRAMFree  float64 `json:"vram_free"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(body, &stats); err != nil || len(stats.Devices) == 0 || stats.Devices[0].VRAMTotal <= 0 {
		return nil, errors.New("unknown vram stats")
	}
	freeGB := stats.Devices[0].VRAMFree / (1024 * 1024 * 1024)
	totalGB := stats.Devices[0].VRAMTotal / (1024 * 1024 * 1024)
	recommendedGB := map[string]float64{modelFamilyCheckpoint: 3, modelFamilyKrea2: 10, modelFamilyFlux2: 16, modelFamilyMiniMaxH3: 20}[family]
	if recommendedGB == 0 {
		recommendedGB = 6
	}
	message := fmt.Sprintf("свободно %.1f из %.1f ГБ; для этой схемы рекомендуется около %.0f ГБ", freeGB, totalGB, recommendedGB)
	if freeGB < recommendedGB {
		return map[string]string{"level": "warning", "label": "VRAM", "message": message + ". Перед запуском закройте тяжёлые задачи или дождитесь освобождения памяти."}, nil
	}
	return map[string]string{"level": "ok", "label": "VRAM", "message": message}, nil
}

func (a *App) handleGenerationRecipes(w http.ResponseWriter, r *http.Request) {
	user := a.currentUser(r)
	switch r.Method {
	case http.MethodGet:
		items, err := a.generationRecipeViews(r.Context(), user.ID)
		if err != nil {
			writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить сохранённые наборы")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"recipes": items})
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 3*maxGenerationRecipePayload)
		if !a.validCSRF(r) {
			writeGenerationError(w, http.StatusForbidden, "проверка безопасности не пройдена")
			return
		}
		if err := r.ParseForm(); err != nil {
			writeGenerationError(w, http.StatusBadRequest, "не удалось прочитать набор параметров")
			return
		}
		name := strings.TrimSpace(r.Form.Get("recipe_name"))
		if len([]rune(name)) < 2 || len([]rune(name)) > 80 {
			writeGenerationError(w, http.StatusBadRequest, "название набора должно содержать от 2 до 80 символов")
			return
		}
		payload, err := encodeGenerationSavedPayload(generationSavedPayload{Version: 1, Values: generationRecipeValues(r.Form, -1)})
		if err != nil {
			writeGenerationError(w, http.StatusBadRequest, err.Error())
			return
		}
		cipher, err := a.contentCipher.Encrypt(string(payload))
		if err != nil {
			writeGenerationError(w, http.StatusInternalServerError, "не удалось защитить сохранённый набор")
			return
		}
		row, err := a.store.SaveGenerationRecipe(r.Context(), user.ID, name, r.Form.Get("template_id"), r.Form.Get("generation_workflow"), cipher)
		if err != nil {
			writeGenerationError(w, http.StatusBadRequest, err.Error())
			return
		}
		view, err := a.generationRecipeView(row)
		if err != nil {
			writeGenerationError(w, http.StatusInternalServerError, "не удалось прочитать сохранённый набор")
			return
		}
		a.audit(r.Context(), &user.ID, "quick_generation_recipe_saved", "quick_generation_recipe", &row.ID, a.clientIP(r), r.UserAgent(), map[string]any{"name": name})
		writeJSON(w, http.StatusCreated, map[string]any{"recipe": view})
	default:
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
	}
}

func (a *App) handleDeleteGenerationRecipe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	if !a.validCSRF(r) {
		writeGenerationError(w, http.StatusForbidden, "проверка безопасности не пройдена")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeGenerationError(w, http.StatusBadRequest, "не удалось прочитать запрос")
		return
	}
	id, err := strconv.ParseInt(strings.TrimSpace(r.Form.Get("recipe_id")), 10, 64)
	if err != nil || id <= 0 {
		writeGenerationError(w, http.StatusBadRequest, "некорректный набор")
		return
	}
	user := a.currentUser(r)
	deleted, err := a.store.DeleteGenerationRecipe(r.Context(), user.ID, id)
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось удалить набор")
		return
	}
	if !deleted {
		http.NotFound(w, r)
		return
	}
	a.audit(r.Context(), &user.ID, "quick_generation_recipe_deleted", "quick_generation_recipe", &id, a.clientIP(r), r.UserAgent(), nil)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (a *App) handleGenerationVariants(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	user := a.currentUser(r)
	items, err := a.generationVariantViews(r.Context(), user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить историю вариантов")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"variants": items})
}

func (a *App) rememberGenerationVariant(ctx context.Context, jobID, userID int64, promptID string, input generationForm, values url.Values) {
	if a.contentCipher == nil || a.store == nil {
		return
	}
	payload, err := encodeGenerationSavedPayload(generationSavedPayload{Version: 1, Values: generationRecipeValues(values, input.Seed)})
	if err != nil {
		logGenerationCompanionError("encode generation variant", err)
		return
	}
	cipher, err := a.contentCipher.Encrypt(string(payload))
	if err != nil {
		logGenerationCompanionError("encrypt generation variant", err)
		return
	}
	if jobID > 0 {
		err = a.store.InsertGenerationVariantForJob(ctx, jobID, userID, promptID, input.TemplateID, input.PresetID, input.ModelName, input.Seed, cipher)
	} else {
		err = a.store.InsertGenerationVariant(ctx, userID, promptID, input.TemplateID, input.PresetID, input.ModelName, input.Seed, cipher)
	}
	if err != nil {
		logGenerationCompanionError("store generation variant", err)
	}
}

func (a *App) generationRecipeViews(ctx context.Context, userID int64) ([]generationRecipeView, error) {
	rows, err := a.store.ListGenerationRecipes(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]generationRecipeView, 0, len(rows))
	for _, row := range rows {
		view, err := a.generationRecipeView(row)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, nil
}

func (a *App) generationRecipeView(row domain.GenerationRecipeRow) (generationRecipeView, error) {
	payload, err := a.decodeGenerationSavedPayload(row.PayloadCipher)
	if err != nil {
		return generationRecipeView{}, err
	}
	return generationRecipeView{ID: row.ID, Name: row.Name, TemplateID: row.TemplateID, WorkflowID: row.WorkflowID, Values: payload.Values, UpdatedAt: row.UpdatedAt}, nil
}

func (a *App) generationVariantViews(ctx context.Context, userID int64) ([]generationVariantView, error) {
	rows, err := a.store.ListGenerationVariants(ctx, userID, 60, time.Now().Add(-a.retentionPolicy().GenerationHistory))
	if err != nil {
		return nil, err
	}
	return a.generationVariantViewsFromRows(ctx, userID, rows)
}

func (a *App) generationLibraryVariantViews(ctx context.Context, userID int64) ([]generationVariantView, error) {
	rows, err := a.store.ListGenerationLibraryVariants(ctx, userID, 500, time.Now().Add(-a.retentionPolicy().GenerationHistory))
	if err != nil {
		return nil, err
	}
	return a.generationVariantViewsFromRows(ctx, userID, rows)
}

func (a *App) generationVariantViewsFromRows(ctx context.Context, userID int64, rows []domain.GenerationVariantRow) ([]generationVariantView, error) {
	promptIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		promptIDs = append(promptIDs, row.PromptID)
	}
	mediaByPrompt, err := a.store.ListGenerationMediaForPrompts(ctx, userID, promptIDs)
	if err != nil {
		return nil, err
	}
	views := make([]generationVariantView, 0, len(rows))
	for _, row := range rows {
		view := generationVariantView{
			ID: row.ID, JobID: row.JobPublicID, RequestID: row.RequestID, ParentJobID: row.ParentJobID,
			PromptID: row.PromptID, TemplateID: row.TemplateID, WorkflowID: row.WorkflowID, ModelName: row.ModelName,
			Seed: row.Seed, State: row.State, CreatedAt: row.CreatedAt,
			FinishedAt: row.FinishedAt, ErrorMessage: row.ErrorMessage,
		}
		if row.UserID != userID {
			return nil, errPostprocessQuoteInvalid
		}
		if isPostprocessJob(domain.GenerationJob{TemplateID: row.TemplateID}) {
			view.Operation = "postprocess"
			view.Postprocess, err = a.decodePostprocessVariant(row)
			if err != nil {
				return nil, err
			}
		} else {
			payload, decodeErr := a.decodeGenerationSavedPayload(row.PayloadCipher)
			if decodeErr != nil {
				return nil, decodeErr
			}
			view.Values = payload.Values
		}
		if row.FinishedAt != nil {
			view.DurationSeconds = int64(row.FinishedAt.Sub(row.CreatedAt).Seconds())
		} else {
			view.DurationSeconds = int64(time.Since(row.CreatedAt).Seconds())
		}
		for _, item := range mediaByPrompt[row.PromptID] {
			view.Media = append(view.Media, generationMediaView{
				ID: item.ID, URL: "/generate/library/" + strconv.FormatInt(item.ID, 10), Filename: item.Filename,
				MediaType: item.MediaType, MIMEType: item.MIMEType, SizeBytes: item.SizeBytes, CreatedUnix: item.CreatedAt.UnixMilli(),
				ExpiresUnix: item.ExpiresAt.UnixMilli(), Sensitive: item.Sensitive || item.VisualPending,
				Pinned: item.Pinned, Favorite: item.Favorite, Tags: item.Tags, Collections: item.Collections,
				GenerationJobID: item.GenerationJobID, GenerationJobPublicID: item.GenerationJobPublicID,
				ReferenceUses: item.ReferenceUses,
			})
		}
		views = append(views, view)
	}
	return views, nil
}

func (a *App) decodeGenerationSavedPayload(ciphertext []byte) (generationSavedPayload, error) {
	if a.contentCipher == nil {
		return generationSavedPayload{}, errors.New("шифрование сохранённых параметров недоступно")
	}
	plain, err := a.contentCipher.Decrypt(ciphertext)
	if err != nil {
		return generationSavedPayload{}, err
	}
	var payload generationSavedPayload
	if err := json.Unmarshal([]byte(plain), &payload); err != nil || payload.Version != 1 || payload.Values == nil {
		return generationSavedPayload{}, errors.New("сохранённый набор имеет неизвестный формат")
	}
	return payload, nil
}

func encodeGenerationSavedPayload(payload generationSavedPayload) ([]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if len(encoded) > maxGenerationRecipePayload {
		return nil, errors.New("набор параметров слишком большой")
	}
	return encoded, nil
}

func generationRecipeValues(form url.Values, resolvedSeed int64) map[string]string {
	values := make(map[string]string)
	for name, raw := range form {
		if !allowedGenerationRecipeField(name) || len(raw) == 0 {
			continue
		}
		value := strings.TrimSpace(raw[0])
		limit := promptassistant.MaxImagePromptCharacters
		if name == "krea_pro_settings" {
			limit = 32768
		}
		if name == "positive_prompt" && strings.TrimSpace(form.Get("template_id")) == "minimax-h3-video" {
			parts := 0
			if form.Get("video_long_enabled") == "true" {
				parts, _ = strconv.Atoi(form.Get("video_long_parts"))
			}
			limit = promptassistant.PromptCharacterLimitForVideo(promptassistant.ModeTextToVideo, parts)
		}
		if utf8.RuneCountInString(value) > limit {
			continue
		}
		values[name] = value
	}
	if resolvedSeed >= 0 {
		values["seed"] = strconv.FormatInt(resolvedSeed, 10)
	}
	return values
}

func generationReferenceField(name, prefix string) bool {
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	position, err := strconv.Atoi(strings.TrimPrefix(name, prefix))
	return err == nil && position >= 1 && position <= maxGenerationReferenceSlots
}

func allowedGenerationReferenceJobField(name string) bool {
	for _, prefix := range []string{"image_role_", "image_source_", "image_source_id_", "image_source_name_"} {
		if generationReferenceField(name, prefix) {
			return true
		}
	}
	return false
}

func allowedGenerationRecipeField(name string) bool {
	if name == "krea_realix_face" || name == "krea_realix_lut" || name == "krea_realix_trigger" || name == "krea_refine_seed" {
		return true
	}
	if strings.HasPrefix(name, "moss_") {
		for _, parameter := range mossWorkflowManifest().Parameters {
			if parameter.Name == name {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(name, "krea_ultra_") || strings.HasPrefix(name, "krea_pro_") {
		for _, parameter := range kreaProWorkflowManifest().Parameters {
			if parameter.Name == name {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(name, "aihub_") {
		if name == "aihub_reference_detail" || name == "aihub_motion_control" || name == "aihub_motion_canvas" || name == "aihub_motion_anchor" || name == "aihub_motion_split" || name == "aihub_motion_turbo" {
			return true
		}
		for _, parameter := range aiHubWorkflowManifest().Parameters {
			if parameter.Name == name {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(name, "input_image") || strings.HasPrefix(name, "assistant_") || name == "csrf" || name == "client_request_id" || name == "recipe_name" {
		return false
	}
	if strings.HasPrefix(name, "lora_") || strings.HasPrefix(name, "lora_model_strength_") || strings.HasPrefix(name, "lora_clip_strength_") {
		return true
	}
	if generationReferenceField(name, "image_role_") {
		return true
	}
	switch name {
	case "template_id", "generation_workflow", "model", "positive_prompt", "negative_prompt", "width", "height", "steps", "cfg", "denoise", "sampler", "scheduler", "seed",
		"video_mode", "video_resolution", "video_aspect", "video_use_source_aspect", "video_aspect_source", "video_swap_dimensions", "video_resize_method", "video_proportion", "video_crop_location", "video_pad_color", "video_quality", "video_duration_seconds", "video_reference_size", "video_reference_start", "video_reference_duration", "video_reference_audio", "video_filename", "video_steps", "video_turbo", "video_sampler", "video_scheduler", "video_shift_video", "video_shift_audio",
		"video_long_enabled", "video_long_parts", "video_long_context", "video_long_transition", "video_photo_motion", "video_photo_motion_parts",
		"video_match_reference_duration", "video_bfs_mode", "video_bfs_turbo", "video_bfs_canvas",
		"video_v12_post", "video_v12_detailer", "video_v12_detailer_quality", "video_v12_face", "video_v12_audio_sync", "video_v12_audio_start", "video_v12_audio_short",
		"video_v12_refmod_1", "video_v12_refmod_2", "video_v12_ref_use_1", "video_v12_ref_use_2", "video_v12_ref_strength_1", "video_v12_ref_strength_2",
		"video_sage_attention", "video_low_vram_attention", "video_low_vram_head_chunks", "video_chunk_feed_forward", "video_chunk_feed_forward_chunks", "video_chunk_feed_forward_threshold", "video_clear_vram", "video_memory_optimize", "video_memory_mlp", "video_memory_chunk_rows", "video_memory_precision", "video_memory_qkv", "video_memory_attention", "video_aimdo_enabled", "video_aimdo_residency", "video_sparse_attention", "video_sparse_budget", "video_sparse_early_schedule", "video_sparse_early_steps", "video_sparse_early_kv", "video_sparse_late_steps", "video_sparse_late_kv", "video_sparse_backend",
		"video_rife_enabled", "video_interpolation_engine", "video_rife_checkpoint", "video_rife_multiplier", "video_rife_fast_mode", "video_rife_ensemble", "video_rife_dtype", "video_rife_compile", "video_rife_batch_size", "video_rtx_enabled", "video_rtx_scale", "video_rtx_quality", "video_color_match", "video_color_method", "video_color_strength", "video_sharpen_enabled", "video_sharpen_method", "video_sharpen_strength", "video_sharpen_radius", "video_sharpen_threshold", "video_sharpen_iterations", "video_audio_start", "video_output_crf",
		"aspect_ratio", "output_megapixels", "dimension_multiple", "max_longest_side", "base_megapixels", "loras_configured", "upscale_steps", "upscale_denoise", "upscale_auto_denoise", "upscale_sampler", "krea_sage_enabled", "krea_sage_mode", "krea_sage_allow_compile", "krea_fp16_accumulation", "detail_enabled", "detail_steps", "detail_denoise", "detail_cfg", "detail_sampler", "detail_scheduler", "color_transfer", "color_method", "color_mode", "color_strength", "image_filter_enabled", "image_filter_brightness", "image_filter_contrast", "image_filter_saturation", "image_filter_sharpness", "image_filter_blur", "image_filter_gaussian", "image_filter_edge", "image_filter_detail", "image_level_black", "image_level_mid", "image_level_white", "source_megapixels", "preserve_original_size", "edit_use_custom_size", "edit_aspect_preset", "edit_swap_dimensions", "edit_resize_method", "edit_proportion", "edit_crop_location", "edit_pad_color", "reference_boost", "grounding_pixels", "upscale_factor", "flux_guidance", "flux_detailer_steps", "flux_active_scale", "flux_token_whiten", "flux_norm_equalize", "flux_upscale_mode", "upscale_cfg", "upscale_scheduler", "post_denoise_blur", "post_denoise_edge", "post_denoise_radius", "post_denoise_strength", "skin_preset", "skin_strength", "skin_coolness", "skin_brightness", "skin_rosy", "skin_evenness", "skin_shadow_lift", "skin_smooth", "skin_texture_preserve", "skin_saturation", "skin_highlight_protect", "skin_mask_sensitivity", "skin_mask_feather", "adjust_hue", "adjust_saturation", "adjust_brightness", "adjust_contrast", "adjust_sharpness", "lut_name", "lut_strength", "lut_enabled":
		return true
	default:
		return false
	}
}

func logGenerationCompanionError(operation string, err error) {
	if err != nil {
		log.Printf("%s: %v", operation, err)
	}
}
