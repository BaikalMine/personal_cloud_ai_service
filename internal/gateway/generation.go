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
	"image"
	"io"
	"log"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"ai-access-gateway/internal/componentinspection"
	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/store"
)

const (
	maxGenerationRequest           = 32 << 10
	maxComfyObjectInfo             = 32 << 20
	maxGenerationHistory           = 32 << 20
	maxArchivedGenerationMedia     = int64(512 << 20)
	maxGenerationOutputFingerprint = int64(2 << 30)
	comfyPriorityNumberBase        = int64(-8_000_000_000_000_000)
)

type generationOutput struct {
	Filename  string `json:"filename"`
	Subfolder string `json:"subfolder"`
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	URL       string `json:"url"`
}

type generationMediaView struct {
	ID                    int64                                `json:"id"`
	URL                   string                               `json:"url"`
	Filename              string                               `json:"filename"`
	MediaType             string                               `json:"media_type"`
	MIMEType              string                               `json:"mime_type,omitempty"`
	SizeBytes             int64                                `json:"size_bytes"`
	CreatedUnix           int64                                `json:"created_unix"`
	ExpiresUnix           int64                                `json:"expires_unix"`
	Sensitive             bool                                 `json:"sensitive"`
	Pinned                bool                                 `json:"pinned"`
	Favorite              bool                                 `json:"favorite"`
	Tags                  []string                             `json:"tags,omitempty"`
	Collections           []domain.GenerationMediaCollection   `json:"collections,omitempty"`
	GenerationJobID       *int64                               `json:"generation_job_id,omitempty"`
	GenerationJobPublicID string                               `json:"generation_job_public_id,omitempty"`
	ReferenceUses         []domain.GenerationMediaReferenceUse `json:"reference_uses,omitempty"`
}

type generationStatus struct {
	PromptID             string                   `json:"prompt_id"`
	JobID                string                   `json:"job_id,omitempty"`
	RequestID            string                   `json:"request_id,omitempty"`
	CorrelationID        string                   `json:"correlation_id,omitempty"`
	JobState             string                   `json:"job_state,omitempty"`
	WorkflowID           string                   `json:"workflow_id,omitempty"`
	State                string                   `json:"state"`
	Message              string                   `json:"message"`
	ErrorCode            string                   `json:"error_code,omitempty"`
	QueuePosition        int                      `json:"queue_position,omitempty"`
	QueueTotal           int                      `json:"queue_total,omitempty"`
	EstimatedWaitSeconds int                      `json:"estimated_wait_seconds,omitempty"`
	Outputs              []generationOutput       `json:"outputs,omitempty"`
	LongVideoProgress    *miniMaxLongProgress     `json:"long_video_progress,omitempty"`
	StageProgress        *generationStageProgress `json:"stage_progress,omitempty"`
	Elapsed              *generationElapsed       `json:"elapsed,omitempty"`
	Known                bool                     `json:"-"`
}

type generationQueueOverview struct {
	Running              int    `json:"running"`
	Pending              int    `json:"pending"`
	CurrentTask          string `json:"current_task"`
	EstimatedWaitSeconds int    `json:"estimated_wait_seconds,omitempty"`
	AverageTaskSeconds   int    `json:"average_task_seconds,omitempty"`
}

type generationQuotaBucketView struct {
	DailyLimit     int   `json:"daily_limit"`
	DailyUsed      int   `json:"daily_used"`
	DailyRemaining int   `json:"daily_remaining"`
	TotalLimit     int64 `json:"total_limit"`
	TotalUsed      int64 `json:"total_used"`
	TotalRemaining int64 `json:"total_remaining"`
}

type generationQuotaView struct {
	Image     generationQuotaBucketView `json:"image"`
	Video     generationQuotaBucketView `json:"video"`
	HasLimits bool                      `json:"has_limits"`
}

type comfyQueueSnapshot struct {
	Running []json.RawMessage `json:"queue_running"`
	Pending []json.RawMessage `json:"queue_pending"`
}

func (a *App) registerGenerationRoutes(mux *http.ServeMux) {
	quick := func(next http.Handler) http.Handler {
		return a.requireAuth(a.requireServiceAccess("quick_generation", next))
	}
	page := quick(http.HandlerFunc(a.handleGeneratePage))
	capabilities := quick(http.HandlerFunc(a.handleGenerationCapabilities))
	gallery := quick(http.HandlerFunc(a.handleGenerationGalleryPage))
	run := quick(http.HandlerFunc(a.handleGenerateRun))
	recover := quick(http.HandlerFunc(a.handleRecoverGeneration))
	promptAssistant := quick(http.HandlerFunc(a.handlePromptAssistant))
	promptAssistantDecision := quick(http.HandlerFunc(a.handlePromptAssistantDecision))
	status := quick(http.HandlerFunc(a.handleGenerateStatus))
	cancel := quick(http.HandlerFunc(a.handleCancelGeneration))
	queue := quick(http.HandlerFunc(a.handleGenerationQueue))
	output := quick(http.HandlerFunc(a.handleGenerationOutput))
	library := quick(http.HandlerFunc(a.handleGenerationLibraryMedia))
	recentLibrary := quick(http.HandlerFunc(a.handleRecentGenerationLibrary))
	libraryImages := quick(a.requireQuickGenerationTypes(quickGenerationImageInputTemplateIDs(), http.HandlerFunc(a.handleGenerationLibraryImages)))
	hideLibrary := quick(http.HandlerFunc(a.handleHideGenerationLibraryMedia))
	pinLibrary := quick(http.HandlerFunc(a.handlePinGenerationLibraryMedia))
	favoriteLibrary := quick(http.HandlerFunc(a.handleFavoriteGenerationLibraryMedia))
	metadataLibrary := quick(http.HandlerFunc(a.handleGenerationLibraryMetadata))
	collectionsLibrary := quick(http.HandlerFunc(a.handleGenerationLibraryCollections))
	deleteCollection := quick(http.HandlerFunc(a.handleDeleteGenerationLibraryCollection))
	bulkHideLibrary := quick(http.HandlerFunc(a.handleBulkHideGenerationLibraryMedia))
	exportLibrary := quick(http.HandlerFunc(a.handleExportGenerationLibraryMedia))
	reuseLibraryImage := quick(a.requireQuickGenerationTypes(quickGenerationImageInputTemplateIDs(), http.HandlerFunc(a.handleReuseGenerationLibraryImage)))
	upload := quick(a.requireQuickGenerationTypes(quickGenerationImageInputTemplateIDs(), a.quickGenerationUploadHandler()))
	uploadAudio := quick(a.requireQuickGenerationTypes([]string{"minimax-h3-video"}, a.quickGenerationAudioUploadHandler()))
	uploadVideo := quick(a.requireQuickGenerationTypes([]string{"minimax-h3-video"}, a.quickGenerationVideoUploadHandler()))
	mux.Handle("/generate", page)
	mux.Handle("/generate/", page)
	mux.Handle("/character-dataset", quick(http.HandlerFunc(a.handleGeneratePage)))
	mux.Handle("/generate/capabilities", capabilities)
	mux.Handle("/generate/ws", a.requireAuth(a.requireServiceAccess("comfyui", a.quickGenerationSocketHandler())))
	mux.Handle("/gallery", gallery)
	mux.Handle("/gallery/", gallery)
	mux.Handle("/generate/upload/image", upload)
	mux.Handle("/generate/upload/audio", uploadAudio)
	mux.Handle("/generate/upload/video", uploadVideo)
	mux.Handle("/generate/run", run)
	mux.Handle("/generate/recover", recover)
	mux.Handle("/generate/submission", quick(http.HandlerFunc(a.handleGenerationSubmission)))
	mux.Handle("/generate/submission/close", quick(http.HandlerFunc(a.handleGenerationSubmission)))
	mux.Handle("/generate/jobs", quick(http.HandlerFunc(a.handleGenerationJobs)))
	mux.Handle("/generate/jobs/detail", quick(http.HandlerFunc(a.handleGenerationJobDetail)))
	mux.Handle("/generate/jobs/passport", quick(http.HandlerFunc(a.handleGenerationPassport)))
	mux.Handle("/generate/jobs/comparison", quick(http.HandlerFunc(a.handleGenerationComparison)))
	mux.Handle("/generate/jobs/output-measurement", quick(http.HandlerFunc(a.handleGenerationOutputMeasurement)))
	mux.Handle("/generate/jobs/repeat/check", quick(http.HandlerFunc(a.handleGenerationRepeat)))
	mux.Handle("/generate/jobs/repeat/submit", quick(http.HandlerFunc(a.handleGenerationRepeat)))
	mux.Handle("/generate/jobs/repeat/discard", quick(http.HandlerFunc(a.handleGenerationRepeat)))
	mux.Handle("/generate/jobs/repeat/status", quick(http.HandlerFunc(a.handleGenerationRepeatStatus)))
	mux.Handle("/generate/jobs/events", quick(http.HandlerFunc(a.handleGenerationJobEvents)))
	mux.Handle("/generate/jobs/cancel", quick(http.HandlerFunc(a.handleGenerationJobCancel)))
	mux.Handle("/generate/jobs/retry", quick(http.HandlerFunc(a.handleGenerationJobRetry)))
	mux.Handle("/generate/batches", quick(http.HandlerFunc(a.handleGenerationBatches)))
	mux.Handle("/generate/batches/cancel", quick(http.HandlerFunc(a.handleGenerationBatchCancel)))
	mux.Handle("/generate/batches/winner", quick(http.HandlerFunc(a.handleGenerationBatchWinner)))
	mux.Handle("/generate/prompt-assistant", promptAssistant)
	mux.Handle("/generate/prompt-assistant/decision", promptAssistantDecision)
	mux.Handle("/generate/prompt-assistant/jobs", quick(http.HandlerFunc(a.handlePromptAssistantJobs)))
	mux.Handle("/generate/prompt-assistant/jobs/cancel", quick(http.HandlerFunc(a.handleCancelPromptAssistantJob)))
	mux.Handle("/generate/status", status)
	mux.Handle("/generate/cancel", cancel)
	mux.Handle("/generate/queue", queue)
	mux.Handle("/generate/output", output)
	mux.Handle("/generate/library/hide", hideLibrary)
	mux.Handle("/generate/library/pin", pinLibrary)
	mux.Handle("/generate/library/favorite", favoriteLibrary)
	mux.Handle("/generate/library/metadata", metadataLibrary)
	mux.Handle("/generate/library/collections", collectionsLibrary)
	mux.Handle("/generate/library/collections/delete", deleteCollection)
	mux.Handle("/generate/library/bulk-hide", bulkHideLibrary)
	mux.Handle("/generate/library/export", exportLibrary)
	mux.Handle("/generate/library/reuse-image", reuseLibraryImage)
	mux.Handle("/generate/library/images", libraryImages)
	mux.Handle("/generate/library/destinations", quick(http.HandlerFunc(a.handleGalleryDestinations)))
	mux.Handle("/generate/library/recent", recentLibrary)
	mux.Handle("/generate/library/", library)
	a.registerGenerationCompanionRoutes(mux, quick)
}

func quickGenerationImageInputTemplateIDs() []string {
	return []string{"image-to-image", "minimax-h3-video"}
}

func (a *App) requireQuickGenerationTypes(templateIDs []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := a.currentUser(r)
		for _, templateID := range templateIDs {
			if user != nil && user.CanUseQuickGenerationType(templateID) {
				next.ServeHTTP(w, r)
				return
			}
		}
		writeGenerationError(w, http.StatusForbidden, "этот тип быстрой генерации недоступен")
	})
}

func (a *App) handleGeneratePage(w http.ResponseWriter, r *http.Request) {
	datasetPage := r.URL.Path == "/character-dataset"
	if r.URL.Path != "/generate" && r.URL.Path != "/generate/" && !datasetPage {
		http.NotFound(w, r)
		return
	}
	user := a.currentUser(r)
	if datasetPage {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
			return
		}
		if err := a.requireCharacterDatasetAccess(r.Context(), user); err != nil {
			if errors.Is(err, store.ErrCharacterDatasetAccess) {
				http.Error(w, "Доступ к датасету персонажа не выдан.", http.StatusForbidden)
			} else {
				http.Error(w, "Не удалось проверить доступ к датасету персонажа.", http.StatusServiceUnavailable)
			}
			return
		}
	}
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		http.Error(w, "не удалось загрузить шаблоны генерации", http.StatusInternalServerError)
		return
	}
	catalog := a.comfyGenerationModels(r.Context())
	presets := buildGenerationPresets(catalog)
	policy, policyErr := a.generationAccessPolicy(r.Context(), user)
	if policyErr != nil {
		http.Error(w, "не удалось загрузить права быстрой генерации", http.StatusInternalServerError)
		return
	}
	quota, quotaErr := a.generationQuotaView(r.Context(), user.ID)
	if quotaErr != nil {
		http.Error(w, "не удалось загрузить лимиты быстрой генерации", http.StatusInternalServerError)
		return
	}
	for index := range presets {
		if presets[index].AdminOnly && user.Role != "admin" {
			presets[index].Restricted = true
			presets[index].Restriction = "Доступно только администратору"
		}
	}
	presets = filterGenerationPresets(presets, policy)
	if datasetPage {
		presets = slices.DeleteFunc(presets, func(preset generationPreset) bool { return preset.ID != characterDatasetPresetID })
	}
	views := make([]workflowView, 0, len(definitions))
	for _, definition := range definitions {
		if datasetPage && definition.ID != "image-to-image" {
			continue
		}
		if definition.ID != "text-to-image" && definition.ID != "image-to-image" && definition.ID != "minimax-h3-video" {
			continue
		}
		if !user.CanUseQuickGenerationType(definition.ID) {
			continue
		}
		view := workflowView{
			ID: definition.ID, Name: definition.Name, Description: definition.Description,
			RequiresImage: definition.RequiresImage, AllowsImages: definition.AllowsImages,
		}
		if manifest, ok := workflowManifestByID(definition.ID); ok {
			view.Name = manifest.Name
			view.Description = manifest.Description
			view.RequiresImage = manifest.requiresInput("image")
			view.AllowsImages = manifest.maximumInput("image") > 0
		}
		if definition.AdminOnly && user.Role != "admin" {
			view.Restricted = true
			view.Restriction = "Доступно только администратору"
		}
		views = append(views, view)
	}
	a.classifyPendingSensitiveContent(r.Context())
	a.queueSensitiveMediaClassification()
	recentMedia := a.recentGenerationMedia(r.Context(), user.ID)
	title, selectedWorkflow := "Быстрая генерация", r.URL.Query().Get("workflow")
	if datasetPage {
		title, selectedWorkflow = "Датасет персонажа", "image-to-image"
	}
	assistantModels, assistantModelsErr := a.assistantModelChoices(r.Context(), user.ID)
	a.render(w, r, "generate", map[string]any{
		"CharacterDatasetPage":             datasetPage,
		"Title":                            title,
		"PromptAssistantDurableJobs":       a.cfg.PromptAssistantDurableJobs,
		"PromptAssistantDefaultLabel":      assistantDefaultModelLabel(a.cfg.PromptAssistantModel),
		"PromptAssistantVisionLabel":       assistantDefaultModelLabel(a.cfg.PromptAssistantVisionModel),
		"PromptAssistantModels":            assistantModels,
		"PromptAssistantModelsUnavailable": assistantModelsErr != nil,
		"Workflows":                        views,
		"ModelGroups":                      catalog.Groups,
		"GenerationPresets":                presets,
		"KreaProRelayScales":               harnessUltraRelayCapability(catalog).ReadyScales,
		"MiniMaxV12PostReady":              miniMaxV12PostReady(catalog),
		"MiniMaxV12DetailerReady":          miniMaxV12DetailerReady(catalog),
		"MiniMaxV12FaceReady":              miniMaxV12Live(catalog) && hasGenerationNodes(catalog.ObjectInfo.Info, "LCH3FacePass"),
		"MiniMaxV12AudioReady":             miniMaxV12Live(catalog) && hasGenerationNodes(catalog.ObjectInfo.Info, "LCH3AudioSync", "LoadAudio", "TrimAudioDuration"),
		"MiniMaxV12RefsReady":              miniMaxV12Live(catalog) && hasGenerationNodes(catalog.ObjectInfo.Info, "LCH3RefModLoad", "LCH3RefModApply"),
		"MiniMaxV12RefMods":                miniMaxV12RefModChoices(catalog, user.Role == "admin"),
		"QuickModels":                      filterGenerationModels(quickGenerationModels(catalog), policy),
		"LoraGroups":                       filterGenerationLoraGroups(catalog.LoraGroups, policy.KreaLoraGroups),
		"MiniMaxLoraGroups":                catalog.MiniMaxLoraGroups,
		"MiniMaxTurboFrames":               miniMaxH3ExternalTurboInstalled(catalog.ObjectInfo.Info, miniMaxH3FrameMode),
		"MiniMaxTurboReferences":           miniMaxH3ExternalTurboInstalled(catalog.ObjectInfo.Info, miniMaxH3ReferenceMode),
		"MiniMaxBFSCharacter":              miniMaxBFSAvailable(catalog.ObjectInfo.Info, miniMaxBFSCharacter, false),
		"MiniMaxBFSMotion":                 miniMaxBFSAvailable(catalog.ObjectInfo.Info, miniMaxBFSMotion, false),
		"MiniMaxBFSTurbo":                  miniMaxBFSAvailable(catalog.ObjectInfo.Info, miniMaxBFSCharacter, true) || miniMaxBFSAvailable(catalog.ObjectInfo.Info, miniMaxBFSMotion, true),
		"MossLoraGroups":                   catalog.MossLoraGroups,
		"QwenLoraGroups":                   catalog.QwenLoraGroups,
		"QwenLoraSlots":                    []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
		"MossLoraSlots":                    []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
		"ComfyOnline":                      catalog.Online,
		"ModelsAvailable":                  catalog.AvailableCount > 0,
		"SelectedWorkflow":                 selectedWorkflow,
		"RecentGenerationMedia":            recentMedia,
		"GenerationQuota":                  quota,
		"CanUseAdvancedGenerationSettings": user.Role == "admin" || user.CanUseAdvancedGenerationSettings,
		"MaxVideoGenerationQuality":        min(maxVideoGenerationQuality(user), miniMaxH3MaxNativeQuality),
	})
}

func (a *App) generationQuotaView(ctx context.Context, userID int64) (generationQuotaView, error) {
	quota, err := a.store.QuickGenerationQuota(ctx, userID)
	if err != nil {
		return generationQuotaView{}, err
	}
	view := generationQuotaView{Image: generationQuotaBucketView{
		DailyLimit: quota.Image.DailyLimit, DailyUsed: quota.Image.DailyUsed,
		TotalLimit: quota.Image.TotalLimit, TotalUsed: quota.Image.TotalUsed,
	}, Video: generationQuotaBucketView{
		DailyLimit: quota.Video.DailyLimit, DailyUsed: quota.Video.DailyUsed,
		TotalLimit: quota.Video.TotalLimit, TotalUsed: quota.Video.TotalUsed,
	}}
	view.Image.finish()
	view.Video.finish()
	view.HasLimits = view.Image.DailyLimit > 0 || view.Image.TotalLimit > 0 || view.Video.DailyLimit > 0 || view.Video.TotalLimit > 0
	return view, nil
}

func (view *generationQuotaBucketView) finish() {
	if view.DailyLimit > 0 {
		view.DailyRemaining = max(0, view.DailyLimit-view.DailyUsed)
	}
	if view.TotalLimit > 0 {
		view.TotalRemaining = max(int64(0), view.TotalLimit-view.TotalUsed)
	}
}

func maxVideoGenerationQuality(user *User) int {
	if user == nil || user.Role == "admin" {
		return 1440
	}
	switch user.MaxVideoGenerationQuality {
	case 480, 720, 1080, 1440:
		return user.MaxVideoGenerationQuality
	default:
		return 1440
	}
}

func enforceGenerationSettingsAccess(user *User, input *generationForm) {
	if user == nil || user.Role == "admin" || user.CanUseAdvancedGenerationSettings || input == nil {
		return
	}
	input.LoraNames = [maxGenerationLoraSlots]string{}
	input.LoraModel = [maxGenerationLoraSlots]float64{}
	input.LoraClip = [maxGenerationLoraSlots]float64{}
	input.LorasConfigured = false
}

func validateVideoGenerationQuality(user *User, input generationForm) error {
	quality := input.VideoQuality
	if quality == 0 {
		quality = miniMaxH3DefaultQuality
	}
	accountLimit := maxVideoGenerationQuality(user)
	qualityLimit := min(accountLimit, miniMaxH3MaxNativeQuality)
	if width, _ := input.aiHubNativeMotionSize(); width != 0 && accountLimit < 1440 {
		return errors.New("для этой учётной записи нативный кадр 720p выходит за ограничение стороны видео")
	}
	if quality > qualityLimit {
		return fmt.Errorf("для этой учётной записи базовое качество видео доступно до %dp; RTX-апскейл в лимит не входит", qualityLimit)
	}
	if input.VideoRTXEnabled {
		scale := input.VideoRTXScale
		if scale == 0 {
			scale = 2
		}
		if scale < 1 || scale > 2 {
			return errors.New("штатный масштаб RTX-апскейла должен быть от 1× до 2×")
		}
	}
	return nil
}

func (a *App) recentGenerationMedia(ctx context.Context, userID int64) []generationMediaView {
	if a.store == nil {
		return nil
	}
	items, err := a.store.ListUserGenerationMedia(ctx, userID, 24)
	if err != nil {
		log.Printf("list user generation media: %v", err)
		return nil
	}
	views := make([]generationMediaView, 0, len(items))
	for _, item := range items {
		views = append(views, generationMediaView{
			ID: item.ID, URL: "/generate/library/" + strconv.FormatInt(item.ID, 10), Filename: item.OriginalName,
			MediaType: item.MediaType, MIMEType: item.MIMEType, SizeBytes: item.SizeBytes, CreatedUnix: item.CreatedAt.UnixMilli(),
			ExpiresUnix: item.ExpiresAt.UnixMilli(), Sensitive: item.Sensitive || item.VisualPending,
			Pinned: item.Pinned, Favorite: item.Favorite,
		})
	}
	return views
}

func (a *App) handleGenerateRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	started := time.Now()
	r.Body = http.MaxBytesReader(w, r.Body, maxGenerationRequest)
	if !a.validCSRF(r) {
		writeGenerationError(w, http.StatusForbidden, "проверка безопасности не пройдена")
		return
	}
	user := a.currentUser(r)
	input, err := parseGenerationForm(r)
	if err != nil {
		writeGenerationError(w, http.StatusBadRequest, err.Error())
		return
	}
	requestID := strings.TrimSpace(r.Form.Get("client_request_id"))
	if requestID == "" {
		requestID = newRequestID()
	}
	if !validGenerationRequestID(requestID) {
		writeGenerationError(w, http.StatusBadRequest, "некорректный идентификатор запуска")
		return
	}
	correlation := strings.TrimSpace(r.Form.Get("correlation_id"))
	if correlation == "" {
		correlation = correlationID(r)
	}
	if !validCorrelationID(correlation) {
		writeGenerationError(w, http.StatusBadRequest, "некорректный идентификатор трассировки")
		return
	}
	var parentJobID *int64
	if parentPublicID := strings.TrimSpace(r.Form.Get("parent_job_id")); parentPublicID != "" {
		parent, parentErr := a.store.GenerationJobByPublicID(r.Context(), user.ID, parentPublicID)
		if errors.Is(parentErr, sql.ErrNoRows) {
			writeGenerationError(w, http.StatusBadRequest, "исходное задание для повтора больше недоступно")
			return
		}
		if parentErr != nil {
			writeGenerationError(w, http.StatusInternalServerError, "не удалось подготовить повтор генерации")
			return
		}
		parentJobID = &parent.ID
	}
	collectionID, err := generationCollectionID(r.PostForm)
	if err != nil {
		writeGenerationCollectionError(w, err)
		return
	}
	job, shouldSubmit, err := a.store.ClaimGenerationJob(r.Context(), domain.CreateGenerationJobParams{
		PublicID: newRequestID(), CorrelationID: correlation, UserID: user.ID, UsernameSnapshot: user.Username, RequestID: requestID, ParentJobID: parentJobID, CollectionID: collectionID,
	})
	if err != nil {
		if errors.Is(err, store.ErrGenerationCollectionMissing) {
			writeGenerationCollectionError(w, err)
			return
		}
		if writeGenerationSubmissionError(w, err, "single", requestID) {
			return
		}
		writeGenerationError(w, http.StatusInternalServerError, "не удалось создать задание генерации")
		return
	}
	jobCtx := generationJobTraceContext(r.Context(), job)
	if !shouldSubmit {
		response := a.generationJobResponse(jobCtx, job)
		response["message"] = "Восстановлена уже отправленная генерация"
		writeJSON(w, http.StatusAccepted, response)
		return
	}
	if _, linkErr := a.store.LinkGenerationJobAssistantEvents(jobCtx, job.ID, user.ID, job.CorrelationID); linkErr != nil {
		log.Printf("link generation job %s assistant audit: %v", job.PublicID, linkErr)
	}
	job, _, err = a.store.TransitionGenerationJob(jobCtx, job.ID, domain.GenerationJobTransitionParams{
		State: domain.GenerationJobPreparing, Message: "Проверяем параметры и workflow",
	})
	if err != nil {
		writeGenerationJobError(w, http.StatusInternalServerError, job, "не удалось подготовить задание")
		return
	}
	preparation, err := a.prepareGeneration(jobCtx, user, input, true)
	if err != nil {
		code := "generation_preflight_failed"
		status := http.StatusBadRequest
		if errors.Is(err, errMinorSexualContent) {
			code = "minor_content_blocked"
			status = http.StatusUnprocessableEntity
			a.audit(jobCtx, &user.ID, "generation_safety_blocked", "quick_generation", nil, a.clientIP(r), r.UserAgent(), map[string]any{"reason": "minor_sexual_content", "job_id": job.PublicID})
		}
		job = a.failGenerationJob(jobCtx, job, code, err.Error(), err)
		writeGenerationJobError(w, status, job, err.Error())
		return
	}
	input = preparation.Input
	inputCount := generationJobInputCount(input)
	if inputCount > 0 {
		job, _, err = a.store.TransitionGenerationJob(jobCtx, job.ID, domain.GenerationJobTransitionParams{
			State: domain.GenerationJobUploading, Message: "Проверяем и закрепляем референсы",
		})
		if err != nil {
			job = a.failGenerationJob(jobCtx, job, "generation_input_state_failed", "Не удалось закрепить референсы", err)
			writeGenerationJobError(w, http.StatusInternalServerError, job, "не удалось подготовить референсы")
			return
		}
	}
	payloadCipher, err := a.generationJobPayloadCipher(input, r.Form)
	if err != nil {
		job = a.failGenerationJob(jobCtx, job, "generation_payload_failed", "Не удалось сохранить параметры запуска", err)
		writeGenerationJobError(w, http.StatusInternalServerError, job, "не удалось сохранить параметры запуска")
		return
	}
	preparedJob, err := a.store.PrepareGenerationJob(jobCtx, job.ID, domain.PreparedGenerationJob{
		InputNames: generationJobInputNames(input),
		TemplateID: input.TemplateID, WorkflowID: input.PresetID, ModelName: input.ModelName, Seed: input.Seed,
		PayloadCipher: payloadCipher, Dependencies: generationJobDependencies(input, user), InputCount: inputCount,
	})
	if err != nil {
		if errors.Is(err, store.ErrGenerationInputUnavailable) {
			job = a.failGenerationJob(jobCtx, job, "generation_input_unavailable", generationInputUnavailableMessage, err)
			writeGenerationJobError(w, http.StatusConflict, job, generationInputUnavailableMessage)
			return
		}
		job = a.failGenerationJob(jobCtx, job, "generation_payload_store_failed", "Не удалось сохранить параметры запуска", err)
		writeGenerationJobError(w, http.StatusInternalServerError, job, "не удалось сохранить параметры запуска")
		return
	}
	job = preparedJob
	job, _, err = a.store.TransitionGenerationJob(jobCtx, job.ID, domain.GenerationJobTransitionParams{
		State: domain.GenerationJobWaitingForResources, Message: "Ожидаем ресурсы",
	})
	if err != nil {
		job = a.failGenerationJob(jobCtx, job, "generation_resource_state_failed", "Не удалось подготовить ресурсы", err)
		writeGenerationJobError(w, http.StatusInternalServerError, job, "не удалось подготовить ресурсы")
		return
	}
	_, _, err = a.store.ReserveQuickGenerationForJob(jobCtx, job.ID, user.ID)
	if err != nil {
		status, message := quickGenerationLimitError(err)
		code := "generation_quota_failed"
		if errors.Is(err, store.ErrQuickGenerationDailyLimit) {
			code = "generation_daily_limit"
		} else if errors.Is(err, store.ErrQuickGenerationTotalLimit) {
			code = "generation_total_limit"
		} else if errors.Is(err, store.ErrQuickGenerationForbidden) {
			code = "generation_access_revoked"
		}
		job = a.failGenerationJob(jobCtx, job, code, message, err)
		writeGenerationJobError(w, status, job, message)
		return
	}
	queuedJob, err := a.store.QueueGenerationJobDispatch(jobCtx, job.ID)
	if err != nil {
		log.Printf("publish generation job %s for dispatch: %v", job.PublicID, err)
		response := a.generationJobResponse(jobCtx, job)
		response["message"] = "Задание сохранено. Проверяем постановку в очередь; повторная отправка не требуется."
		writeJSON(w, http.StatusAccepted, response)
		return
	}
	job = queuedJob
	bytesIn := r.ContentLength
	if bytesIn < 0 {
		bytesIn = 0
	}
	a.recordProxyRequest(jobCtx, user.ID, "comfyui", http.MethodPost, quickGenerationTelemetryPath(requestID), http.StatusAccepted, time.Since(started), bytesIn, 0, false, a.clientIP(r), r.UserAgent())
	a.incProxyCount("comfyui", http.StatusAccepted)
	response := a.generationJobResponse(jobCtx, job)
	if quota, quotaErr := a.generationQuotaView(jobCtx, user.ID); quotaErr != nil {
		log.Printf("load quick generation quota for user %d: %v", user.ID, quotaErr)
	} else {
		response["quota"] = quota
	}
	writeJSON(w, http.StatusAccepted, response)
}

func quickGenerationTelemetryPath(requestID string) string {
	return "/generate/run/" + strings.TrimSpace(requestID)
}

func validGenerationRequestID(value string) bool {
	if len(value) < 16 || len(value) > 96 {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' || char == '_' {
			continue
		}
		return false
	}
	return true
}

type generationPreparation struct {
	Postprocess      *postprocessDispatchPreparation
	Input            generationForm
	Definition       workflowDefinition
	Model            generationModel
	Prompt           map[string]any
	ObjectInfo       comfyObjectInfoSnapshot
	FileObservations *componentinspection.Response
	Repeat           *generationRepeatConstraint
}

// prepareGeneration is deliberately shared by the preflight endpoint and the
// real submission path so an item reported as ready is checked by the same
// model, LoRA, workflow and image rules at submission time.
func (a *App) prepareGeneration(ctx context.Context, user *User, input generationForm, resolveSeed bool) (generationPreparation, error) {
	if isRetiredFlux2Selection(input.TemplateID) || isRetiredFlux2Selection(input.PresetID) ||
		isRetiredFlux2Selection(input.ModelID) || isRetiredFlux2Selection(input.ModelFamily) || isFlux2ModelReference(input.ModelName) {
		return generationPreparation{}, errFlux2Retired
	}
	if input.KreaDatasetIdentity {
		if err := a.requireCharacterDatasetAccess(ctx, user); err != nil {
			return generationPreparation{}, err
		}
	}
	if err := validateGenerationPrompt(input.Positive, input.AssistantOriginal, input.AssistantSuggestion); err != nil {
		return generationPreparation{}, err
	}
	definitions, err := loadWorkflowDefinitions()
	if err != nil {
		return generationPreparation{}, errors.New("не удалось загрузить шаблоны генерации")
	}
	if input.TemplateID != "text-to-image" && input.TemplateID != "image-to-image" && input.TemplateID != "minimax-h3-video" {
		return generationPreparation{}, errors.New("неизвестный шаблон workflow")
	}
	definition, ok := findWorkflow(definitions, input.TemplateID)
	if !ok {
		return generationPreparation{}, errors.New("неизвестный шаблон workflow")
	}
	if user == nil || !user.CanUseQuickGenerationType(input.TemplateID) {
		return generationPreparation{}, errors.New("этот тип быстрой генерации отключён администратором")
	}
	if definition.AdminOnly && user.Role != "admin" {
		return generationPreparation{}, errors.New("этот сценарий доступен только администратору")
	}
	enforceGenerationSettingsAccess(user, &input)
	catalog := a.comfyGenerationModels(ctx)
	preset, ok := findGenerationPreset(buildGenerationPresets(catalog), input.PresetID, input.TemplateID)
	if !ok {
		return generationPreparation{}, errors.New("выбранный workflow больше не доступен")
	}
	if input.isAIHub() {
		definition, ok = findWorkflow(definitions, input.PresetID)
		if !ok {
			return generationPreparation{}, errors.New("workflow AIHUB не найден")
		}
		input.VideoMode = miniMaxH3ReferenceMode
	}
	model, ok := catalog.byID[preset.ModelID]
	if input.ModelID != "" {
		model, ok = catalog.byID[input.ModelID]
	}
	if !ok {
		return generationPreparation{}, errors.New("модель, привязанная к workflow, больше не доступна в ComfyUI")
	}
	if model.Family != preset.Family {
		return generationPreparation{}, errors.New("эта модель не разрешена для выбранного workflow")
	}
	if input.isAIHub() && !model.AIHubOnly {
		return generationPreparation{}, errors.New("для AIHUB выберите совместимую модель Turbo или Ref2VA")
	}
	if model.AIHubOnly && !input.isAIHub() {
		return generationPreparation{}, errors.New("эта модель доступна только для workflow AIHUB")
	}
	if input.TemplateID == "image-to-image" && model.Family == modelFamilyKrea2 && model.ID != preset.ModelID {
		return generationPreparation{}, errors.New("для Krea2: редактирование доступна только совместимая оригинальная Turbo-модель")
	}
	if !model.Available {
		return generationPreparation{}, errors.New(model.Reason)
	}
	if requiresImageEditingSupport(definition) && !model.SupportsImage {
		return generationPreparation{}, errors.New("выбранная модель пока не подготовлена для редактирования фото")
	}
	input.ModelName = model.Name
	input.ModelFamily = model.Family
	input.TextEncoder = model.TextEncoder
	input.VAE = model.VAE
	input.AudioVAE = model.AudioVAE
	input.ReferenceModel = model.ReferenceModel
	input.Lora = model.Lora
	input.IdentityLora = model.IdentityLora
	if input.KreaDatasetIdentity && model.IdentityLoraV2 != "" {
		input.IdentityLora = model.IdentityLoraV2
	}
	input.VideoIntegratedTurbo = model.VideoIntegratedTurbo
	input.VideoReferenceOnly = model.VideoReferenceOnly
	if input.usesMiniMaxBFS() {
		if err := normalizeMiniMaxBFS(&input); err != nil {
			return generationPreparation{}, err
		}
		if !miniMaxBFSAvailable(catalog.ObjectInfo.Info, input.VideoBFSMode, input.VideoBFSTurbo) {
			return generationPreparation{}, errors.New("BFS: необходимые ноды или веса выбранного режима не установлены")
		}
	}
	if input.PresetID == kreaUltraPresetID {
		input.TextEncoder = exactModel(comfyChoiceStrings(catalog.ObjectInfo.Info, "CLIPLoader", "clip_name"), "qwen3vl_4b_bf16.safetensors")
		input.VAE = exactModel(comfyChoiceStrings(catalog.ObjectInfo.Info, "VAELoader", "vae_name"), "qwen_image_vae.safetensors")
		if input.TextEncoder == "" || input.VAE == "" || !hasGenerationNodes(catalog.ObjectInfo.Info, "GatewayKreaUltraSampler") {
			return generationPreparation{}, errors.New("Ультра качество: необходимые ноды, энкодер или VAE недоступны")
		}
	}
	if input.PresetID == kreaProPresetID && input.KreaProMode != "text" && !user.CanUseQuickGenerationType("image-to-image") {
		return generationPreparation{}, errors.New("редактирование фото недоступно для этой учётной записи")
	}
	if input.PresetID == kreaProPresetID {
		if err := validateQuickKreaProUpscaler(input, catalog); err != nil {
			return generationPreparation{}, err
		}
	}
	if model.Family == modelFamilyMiniMaxH3 {
		input.VideoQuality = migrateMiniMaxH3NativeQuality(input.VideoQuality)
		if err := validateVideoGenerationQuality(user, input); err != nil {
			return generationPreparation{}, err
		}
		if input.VideoSteps == 0 && (!input.VideoTurbo || input.VideoIntegratedTurbo) {
			input.VideoSteps = model.DefaultSteps
		}
		if input.VideoSampler == "" {
			input.VideoSampler = model.DefaultSampler
		}
		if input.VideoShiftVideo == 0 {
			input.VideoShiftVideo = model.DefaultVideoShift
		}
		if input.VideoShiftAudio == 0 {
			input.VideoShiftAudio = model.DefaultAudioShift
		}
	}
	if model.Family == modelFamilyKrea2 {
		if input.TemplateID == "image-to-image" {
			if input.IdentityLora == "" {
				return generationPreparation{}, errors.New("не установлена обязательная LoRA Krea2 для сохранения внешности")
			}
			input.LoraNames = [maxGenerationLoraSlots]string{}
			input.LoraModel = [maxGenerationLoraSlots]float64{}
			input.LoraClip = [maxGenerationLoraSlots]float64{}
		} else if !input.LorasConfigured && input.PresetID != kreaUltraPresetID && input.PresetID != kreaProPresetID {
			input.LoraNames[0] = model.Lora
			input.LoraModel[0] = model.LoraStrength
			input.LoraClip[0] = 1
		} else {
			for _, name := range input.LoraNames {
				if name != "" && !generationLoraAllowed(catalog.LoraGroups, name) {
					return generationPreparation{}, errors.New("выбранная LoRA недоступна для PhotoFlow Krea2")
				}
			}
		}
	} else if model.Family == modelFamilyFlux2 {
		for _, name := range input.LoraNames {
			if name != "" && !generationLoraAllowed(catalog.FluxLoraGroups, name) {
				return generationPreparation{}, errors.New("выбранная LoRA недоступна для Flux2")
			}
		}
	} else if model.Family == modelFamilyQwen21 {
		for _, name := range input.LoraNames {
			if name != "" && !generationLoraAllowed(catalog.QwenLoraGroups, name) {
				return generationPreparation{}, errors.New("выбранная LoRA недоступна для Qwen Image 2.1")
			}
		}
	} else if model.Family == modelFamilyMoss {
		for _, name := range input.LoraNames {
			if name != "" && !generationLoraAllowed(catalog.MossLoraGroups, name) {
				return generationPreparation{}, errors.New("выбранная LoRA недоступна для MOSS Image")
			}
		}
	} else if model.Family == modelFamilyMiniMaxH3 {
		if err := validateMiniMaxV12Availability(input, catalog, user.Role == "admin"); err != nil {
			return generationPreparation{}, err
		}
		if input.VideoV12Detailer {
			input.ReferenceModel = exactModel(comfyChoiceStrings(catalog.ObjectInfo.Info, "UNETLoader", "unet_name"), miniMaxH3ReferenceWeights)
		}
		for _, name := range input.LoraNames {
			if name != "" && !generationLoraAllowed(catalog.MiniMaxLoraGroups, name) {
				return generationPreparation{}, errors.New("выбранная LoRA недоступна для MiniMax H3")
			}
		}
	} else {
		input.LoraNames = [maxGenerationLoraSlots]string{}
		input.LoraModel = [maxGenerationLoraSlots]float64{}
		input.LoraClip = [maxGenerationLoraSlots]float64{}
	}
	if err := a.assertGenerationPolicy(ctx, user, preset, model, input, catalog); err != nil {
		return generationPreparation{}, err
	}
	if model.Family != modelFamilyCheckpoint && definition.Builder == "" {
		definitionID := input.TemplateID + "-" + model.Family
		if input.PresetID == kreaUltraPresetID {
			definitionID = kreaUltraDefinitionID
		}
		if input.PresetID == kreaProPresetID {
			definitionID = kreaProDefinitionID
		}
		if input.PresetID == kreaRealixPresetID {
			definitionID = kreaRealixDefinitionID
		}
		definition, ok = findWorkflow(definitions, definitionID)
		if !ok {
			return generationPreparation{}, errors.New("workflow для выбранного семейства моделей не найден")
		}
	}
	if resolveSeed && input.Seed < 0 {
		input.Seed, err = randomSeed()
		if err != nil {
			return generationPreparation{}, errors.New("не удалось подготовить случайный seed")
		}
	}
	if definition.RequiresImage || (definition.AllowsImages && input.imageCount() > 0) {
		maxImages := generationInputImageLimit(input, model.Family)
		if input.imageCount() > maxImages {
			return generationPreparation{}, fmt.Errorf("для этого workflow доступно не более %d изображений", maxImages)
		}
		for _, image := range input.images() {
			if err := a.validateGenerationImage(image, user.ID); err != nil {
				return generationPreparation{}, err
			}
		}
	}
	if strings.TrimSpace(input.InputAudio) != "" {
		if model.Family != modelFamilyMiniMaxH3 {
			return generationPreparation{}, errors.New("аудиореференс доступен только для MiniMax H3")
		}
		if err := a.validateGenerationAudio(input.InputAudio, user.ID); err != nil {
			return generationPreparation{}, err
		}
	}
	if strings.TrimSpace(input.InputVideo) != "" {
		if model.Family != modelFamilyMiniMaxH3 {
			return generationPreparation{}, errors.New("видеореференс доступен только для MiniMax H3")
		}
		if err := a.validateGenerationVideo(input.InputVideo, user.ID); err != nil {
			return generationPreparation{}, err
		}
	}
	if input.isAIHub() {
		if err := normalizeAIHubWithCanvas(&input, func() error {
			if err := a.resolveAIHubDuration(ctx, user.ID, &input); err != nil {
				return err
			}
			return a.resolveMiniMaxH3ReferenceDimensions(ctx, &input)
		}); err != nil {
			return generationPreparation{}, err
		}
		if err := resolveAIHubModels(&input, catalog.ObjectInfo.Info); err != nil {
			return generationPreparation{}, err
		}
	} else if model.Family == modelFamilyMiniMaxH3 {
		if err := normalizeMiniMaxPhotoMotion(&input); err != nil {
			return generationPreparation{}, err
		}
		if definition.Builder == "minimax_h3" && input.VideoMatchReferenceDuration {
			if err := a.resolveMiniMaxReferenceDuration(ctx, user.ID, &input); err != nil {
				return generationPreparation{}, err
			}
			if err := normalizeMiniMaxBFS(&input); err != nil {
				return generationPreparation{}, err
			}
		}
		if err := a.resolveMiniMaxH3ReferenceDimensions(ctx, &input); err != nil {
			return generationPreparation{}, err
		}
	}
	prompt, err := definition.buildPrompt(input)
	if err != nil {
		return generationPreparation{}, err
	}
	if definition.ID == "image-to-image-krea2" {
		applyKrea2EditDenoiseCompatibility(catalog.ObjectInfo.Schema, prompt)
		if input.KreaDatasetIdentity {
			applyCharacterDatasetIdentityGraph(catalog.ObjectInfo.Schema, prompt)
		}
	}
	applyRTXVideoDefaults(catalog.ObjectInfo.Schema, prompt)
	if input.VideoV12Post {
		applyMiniMaxV12RelayProtection(catalog.ObjectInfo.Schema, prompt)
	}
	if issues := validateComfyPrompt(catalog.ObjectInfo.Schema, prompt); len(issues) > 0 {
		return generationPreparation{}, &workflowCompatibilityError{Issues: issues}
	}
	return generationPreparation{Input: input, Definition: definition, Model: model, Prompt: prompt, ObjectInfo: catalog.ObjectInfo}, nil
}

// requiresImageEditingSupport distinguishes an image-edit pipeline from a
// workflow that merely consumes a reference frame, such as MiniMax H3.
func requiresImageEditingSupport(definition workflowDefinition) bool {
	return definition.RequiresImage && definition.Builder != "minimax_h3" && definition.Builder != "aihub_minimax"
}

func (a *App) generationRunResponse(ctx context.Context, promptID string) map[string]any {
	response := map[string]any{"prompt_id": promptID, "message": "Генерация поставлена в очередь", "state": "queued"}
	if queued, running, position, total, err := a.generationQueueState(ctx, promptID); err == nil {
		if running {
			response["state"] = "running"
		} else if queued {
			response["queue_position"] = position
			response["queue_total"] = total
			if overview, overviewErr := a.generationQueueOverview(ctx); overviewErr == nil && overview.AverageTaskSeconds > 0 {
				response["estimated_wait_seconds"] = (position + overview.Running) * overview.AverageTaskSeconds
			}
		}
	}
	return response
}

func (a *App) handleRecoverGeneration(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	requestID := strings.TrimSpace(r.URL.Query().Get("request_id"))
	if !validGenerationRequestID(requestID) {
		writeGenerationError(w, http.StatusBadRequest, "некорректный идентификатор запуска")
		return
	}
	user := a.currentUser(r)
	job, err := a.store.GenerationJobByRequest(r.Context(), user.ID, requestID)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось восстановить запуск")
		return
	}
	job = a.reconcileGenerationClientJob(r.Context(), job, user.ID)
	jobCtx := generationJobTraceContext(r.Context(), job)
	response := a.generationJobResponse(jobCtx, job)
	statusCode := http.StatusOK
	if job.PromptID == "" && !job.State.Terminal() {
		statusCode = http.StatusAccepted
		if job.CancellationRequestedAt != nil {
			response["message"] = "Отмена запрошена. Проверяем завершение передачи в ComfyUI."
		} else if job.DispatchQueuedAt != nil && job.SubmissionStartedAt == nil {
			response["message"] = "Задание сохранено и ожидает запуска на сервере."
			if job.DispatchUntil != nil && job.StatusMessage != "" {
				response["message"] = job.StatusMessage
			}
		} else {
			response["message"] = "Запуск ещё подтверждается. Проверяем очередь ComfyUI."
		}
	}
	writeJSON(w, statusCode, response)
}

func (a *App) handleCancelGeneration(w http.ResponseWriter, r *http.Request) {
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
	promptID := strings.TrimSpace(r.Form.Get("prompt_id"))
	if !validComfyPromptID(promptID) {
		writeGenerationError(w, http.StatusBadRequest, "некорректный идентификатор генерации")
		return
	}
	user := a.currentUser(r)
	job, err := a.store.GenerationJobByPromptID(r.Context(), promptID)
	if errors.Is(err, sql.ErrNoRows) {
		a.handleLegacyCancelGeneration(w, r, user, promptID)
		return
	}
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить задание генерации")
		return
	}
	if job.UserID == nil || *job.UserID != user.ID {
		http.NotFound(w, r)
		return
	}
	jobCtx := generationJobTraceContext(r.Context(), job)
	if job.State.Terminal() {
		response := a.generationJobResponse(jobCtx, job)
		response["cancelled"] = job.State == domain.GenerationJobCancelled
		writeJSON(w, http.StatusOK, response)
		return
	}
	job, _, err = a.store.RequestGenerationJobCancellation(jobCtx, job.ID, user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusConflict, "генерацию уже нельзя отменить")
		return
	}
	job, cancelled, err := a.continueGenerationJobCancellation(jobCtx, job)
	if err != nil {
		if errors.Is(err, errGenerationCancellationNotSent) {
			if cleared, _, clearErr := a.store.ClearGenerationJobCancellation(jobCtx, job.ID, user.ID, "Генерация продолжается"); clearErr == nil {
				job = cleared
			}
		}
		writeGenerationError(w, http.StatusBadGateway, "не удалось отменить генерацию: "+err.Error())
		return
	}
	if cancelled {
		a.audit(jobCtx, &user.ID, "quick_generation_cancelled", "comfyui", nil, a.clientIP(r), r.UserAgent(), map[string]any{"prompt_id": promptID, "job_id": job.PublicID})
	}
	response := a.generationJobResponse(jobCtx, job)
	response["cancelled"] = cancelled
	statusCode := http.StatusAccepted
	if job.State.Terminal() {
		statusCode = http.StatusOK
	}
	writeJSON(w, statusCode, response)
}

func (a *App) handleLegacyCancelGeneration(w http.ResponseWriter, r *http.Request, user *User, promptID string) {
	owned, err := a.generationOwned(r.Context(), promptID, user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось проверить владельца генерации")
		return
	}
	if !owned {
		http.NotFound(w, r)
		return
	}
	queued, running, _, _, err := a.generationQueueState(r.Context(), promptID)
	if err != nil {
		writeGenerationError(w, http.StatusBadGateway, "не удалось получить очередь ComfyUI: "+err.Error())
		return
	}
	if queued {
		err = a.cancelQueuedComfyGeneration(r.Context(), promptID)
	} else if running {
		err = a.interruptRunningComfyGeneration(r.Context(), promptID)
	}
	if err != nil {
		writeGenerationError(w, http.StatusBadGateway, "не удалось отменить генерацию: "+err.Error())
		return
	}
	a.releaseMiningPauseForGeneration(r.Context(), promptID)
	a.releaseComfyMemoryIfIdle(r.Context())
	a.scheduleComfyMemoryRelease()
	a.generationMu.Lock()
	delete(a.generationJobs, promptID)
	a.generationMu.Unlock()
	a.syncGenerationAuditState(r.Context(), user.ID, promptID, "cancelled")
	message := "Генерация уже завершилась."
	if queued || running {
		message = "Генерация отменена."
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": queued || running, "message": message})
}

func (a *App) cancelQueuedComfyGeneration(ctx context.Context, promptID string) error {
	return a.postComfyGenerationControl(ctx, "/queue", map[string]any{"delete": []string{promptID}})
}

func (a *App) interruptRunningComfyGeneration(ctx context.Context, promptID string) error {
	if !validComfyPromptID(promptID) {
		return errors.New("invalid ComfyUI prompt id")
	}
	return a.postComfyGenerationControl(ctx, "/api/jobs/"+promptID+"/cancel", nil)
}

func (a *App) postComfyGenerationControl(ctx context.Context, endpointPath string, document any) error {
	var body io.Reader = http.NoBody
	if document != nil {
		encoded, err := json.Marshal(document)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, endpointPath)
	endpoint.RawQuery = ""
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint.String(), body)
	if err != nil {
		return err
	}
	if document != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	response, err := (&http.Client{Timeout: 10 * time.Second, CheckRedirect: rejectUpstreamRedirect}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("ComfyUI вернул HTTP %d", response.StatusCode)
	}
	return nil
}

func quickGenerationLimitError(err error) (int, string) {
	var limitErr *store.QuickGenerationLimitError
	kind := "генераций изображений"
	if errors.As(err, &limitErr) && limitErr.Kind == store.QuickGenerationVideoQuota {
		kind = "генераций видео"
	}
	switch {
	case errors.Is(err, store.ErrQuickGenerationDailyLimit):
		return http.StatusTooManyRequests, "достигнут суточный лимит " + kind
	case errors.Is(err, store.ErrQuickGenerationTotalLimit):
		return http.StatusTooManyRequests, "достигнут общий лимит " + kind
	case errors.Is(err, store.ErrQuickGenerationForbidden):
		return http.StatusForbidden, "доступ к быстрой генерации закрыт"
	default:
		log.Printf("reserve quick generation: %v", err)
		return http.StatusInternalServerError, "не удалось проверить лимит генераций"
	}
}

func (a *App) quickGenerationUploadHandler() http.Handler {
	return a.quickGenerationUploadHandlerWithLimit(maxComfyUploadBody, "image")
}

func (a *App) quickGenerationAudioUploadHandler() http.Handler {
	return a.quickGenerationUploadHandlerWithLimit(32<<20, "audio")
}

func (a *App) quickGenerationVideoUploadHandler() http.Handler {
	return a.quickGenerationUploadHandlerWithLimit(512<<20, "video")
}

func (a *App) quickGenerationUploadHandlerWithLimit(maxBody int64, kind string) http.Handler {
	proxy := a.proxyRootHandler("comfyui", a.cfg.ComfyUIUpstream, a.cfg.ComfyUIUpstreamAuthHeader)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		ctx := context.WithValue(r.Context(), comfyUploadPolicyKey{}, comfyUploadPolicy{MaxBody: maxBody, Kind: kind})
		cloned := r.Clone(ctx)
		cloned.URL.Path = "/upload/image"
		cloned.URL.RawPath = ""
		proxy.ServeHTTP(w, cloned)
	})
}

func generationInputImageLimit(input generationForm, family string) int {
	if input.PresetID == miniMaxImageEditPresetID {
		return miniMaxImageEditMaxImages
	}
	if input.PresetID == kreaProPresetID {
		return 4
	}
	if input.PresetID == kreaRealixPresetID {
		return 1
	}
	if input.isAIHub() {
		if input.AIHubMode == "carousel" {
			return 5
		}
		return 9
	}
	return maxGenerationInputImages(family)
}

func maxGenerationInputImages(family string) int {
	switch family {
	case modelFamilyMoss, modelFamilyMiniMaxImage:
		return 0
	case modelFamilyFlux2:
		return 4
	case modelFamilyKrea2:
		return 2
	case modelFamilyQwen21:
		return 10
	case modelFamilyMiniMaxH3:
		return 4
	default:
		return 1
	}
}

const generationStatusUnavailableMessage = "ComfyUI временно недоступен. Задание сохранено; состояние будет проверено повторно."

func (a *App) handleGenerateStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	promptID := strings.TrimSpace(r.URL.Query().Get("prompt_id"))
	if !validComfyPromptID(promptID) {
		writeGenerationError(w, http.StatusBadRequest, "некорректный идентификатор генерации")
		return
	}
	user := a.currentUser(r)
	job, err := a.store.GenerationJobByPromptID(r.Context(), promptID)
	if errors.Is(err, sql.ErrNoRows) {
		a.handleLegacyGenerateStatus(w, r, user, promptID)
		return
	}
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось загрузить задание генерации")
		return
	}
	if job.UserID == nil || *job.UserID != user.ID {
		http.NotFound(w, r)
		return
	}
	jobCtx := generationJobTraceContext(r.Context(), job)
	if job.State.Terminal() {
		writeJSON(w, http.StatusOK, generationStatusForJob(job, generationStatus{}))
		return
	}
	if job.CancellationRequestedAt != nil {
		updated, _, cancelErr := a.continueGenerationJobCancellation(jobCtx, job)
		if cancelErr != nil {
			log.Printf("continue cancellation for generation job %s: %v", job.PublicID, cancelErr)
		} else {
			job = updated
		}
		writeJSON(w, http.StatusOK, generationStatusForJob(job, generationStatus{}))
		return
	}
	status, err := a.fetchGenerationStatus(jobCtx, promptID, user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusBadGateway, generationStatusUnavailableMessage)
		return
	}
	if projectionErr := a.ensureGenerationJobProjections(jobCtx, job); projectionErr != nil {
		log.Printf("ensure generation job %s projections: %v", job.PublicID, projectionErr)
	}
	updated, reconcileErr := a.reconcileGenerationJobStatus(jobCtx, job, status)
	if reconcileErr != nil {
		log.Printf("reconcile generation job %s status: %v", job.PublicID, reconcileErr)
	} else {
		job = updated
	}
	status.LongVideoProgress = a.generationMiniMaxLongProgress(jobCtx, job)
	status.StageProgress = a.generationStageProgress(jobCtx, job)
	writeJSON(w, http.StatusOK, generationStatusForJob(job, status))
}

func (a *App) handleLegacyGenerateStatus(w http.ResponseWriter, r *http.Request, user *User, promptID string) {
	owned, err := a.generationOwned(r.Context(), promptID, user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusInternalServerError, "не удалось проверить владельца генерации")
		return
	}
	if !owned {
		http.NotFound(w, r)
		return
	}
	status, err := a.fetchGenerationStatus(r.Context(), promptID, user.ID)
	if err != nil {
		writeGenerationError(w, http.StatusBadGateway, generationStatusUnavailableMessage)
		return
	}
	if status.State == "completed" || status.State == "error" {
		a.syncGenerationAuditState(r.Context(), user.ID, promptID, status.State)
		a.releaseComfyMemoryIfIdle(r.Context())
		a.scheduleComfyMemoryRelease()
		a.releaseMiningPauseForGeneration(r.Context(), promptID)
	} else if status.State == "running" {
		a.syncGenerationAuditState(r.Context(), user.ID, promptID, status.State)
	}
	writeJSON(w, http.StatusOK, status)
}

func (a *App) handleGenerationQueue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	overview, err := a.generationQueueOverview(r.Context())
	if err != nil {
		writeGenerationError(w, http.StatusBadGateway, "не удалось получить очередь генерации: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func (a *App) submitComfyPrompt(ctx context.Context, userID int64, jobPublicID string, priority bool, prompt map[string]any, beforeSend func(context.Context) error) (promptID string, err error) {
	started := time.Now()
	defer func() {
		a.observeServiceCall(ctx, dependencyComfyUI, "submit_prompt", started, err, false, "comfy_submit_failed", "")
	}()
	releaseAdmission, err := a.acquireComfyPromptAdmission(ctx, userID)
	if err != nil {
		return "", err
	}
	defer releaseAdmission()
	attachGenerationOutputPrefixes(prompt, jobPublicID)
	document := comfyPromptDocument(a.comfyClientID(userID), jobPublicID, priority, prompt)
	body, err := json.Marshal(document)
	if err != nil {
		return "", err
	}
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/prompt")
	endpoint.RawQuery = ""
	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	if beforeSend == nil {
		return "", errors.New("generation dispatch confirmation is required")
	}
	if err := beforeSend(requestCtx); err != nil {
		return "", err
	}
	if err := a.authorizeManagedComfyGPURequest(requestCtx, request, userID, jobPublicID); err != nil {
		return "", err
	}
	response, err := (&http.Client{Timeout: 20 * time.Second, CheckRedirect: rejectUpstreamRedirect}).Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if comfyPromptValidationRejected(response.StatusCode, responseBody) {
			return "", fmt.Errorf("%w: %s", errComfyPromptRejected, truncate(string(responseBody), 300))
		}
		return "", fmt.Errorf("HTTP %d: %s", response.StatusCode, truncate(string(responseBody), 300))
	}
	var result struct {
		PromptID   string         `json:"prompt_id"`
		NodeErrors map[string]any `json:"node_errors"`
	}
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return "", fmt.Errorf("некорректный ответ ComfyUI: %w", err)
	}
	if result.PromptID == "" {
		if len(result.NodeErrors) > 0 {
			return "", errors.New("ComfyUI отклонил узлы workflow")
		}
		return "", errors.New("ComfyUI не вернул prompt_id")
	}
	if !validComfyPromptID(result.PromptID) {
		return "", errors.New("ComfyUI вернул некорректный prompt_id")
	}
	return result.PromptID, nil
}

// attachGenerationOutputPrefixes keeps ComfyUI filenames unique across service
// restarts. A reused name could otherwise point a cleanup tombstone at a newer,
// unrelated output with different bytes.
func attachGenerationOutputPrefixes(prompt map[string]any, jobPublicID string) {
	jobPublicID = strings.TrimSpace(jobPublicID)
	if jobPublicID == "" {
		return
	}
	suffix := "-" + jobPublicID
	for _, rawNode := range prompt {
		node, ok := rawNode.(map[string]any)
		if !ok {
			continue
		}
		inputs, ok := node["inputs"].(map[string]any)
		if !ok {
			continue
		}
		if node["class_type"] == "LCSaveImage" && inputs["path"] == "gateway-krea-pro" {
			if filename, ok := inputs["filename"].(string); ok && !strings.HasSuffix(filename, suffix) {
				inputs["filename"] = filename + suffix
			}
		}
		prefix, ok := inputs["filename_prefix"].(string)
		if node["class_type"] == "MiniMaxH3LongReferenceSampler" {
			inputs["cache_name"] = "gateway-minimax-long/" + jobPublicID
		}
		if node["class_type"] == miniMaxPhotoMotionLoopClass {
			inputs["chain_id"] = "gateway-photo-motion-" + jobPublicID
		}
		if !ok {
			continue
		}
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			prefix = "AI-Gateway"
		}
		if !strings.HasSuffix(prefix, suffix) {
			inputs["filename_prefix"] = strings.TrimRight(prefix, "-_") + suffix
		}
	}
}

func comfyPromptDocument(clientID, jobPublicID string, priority bool, prompt map[string]any) map[string]any {
	// ComfyUI extensions inspect this standard metadata before execution. A real
	// workflow object prevents them from treating a missing extra_pnginfo entry
	// as malformed while keeping the gateway API prompt independent of the UI.
	workflow := map[string]any{
		"id":           "ai-access-gateway",
		"version":      0.4,
		"nodes":        []any{},
		"links":        []any{},
		"groups":       []any{},
		"config":       map[string]any{},
		"seed_widgets": map[string]any{},
	}
	extraData := map[string]any{"extra_pnginfo": map[string]any{"workflow": workflow}}
	if jobPublicID = strings.TrimSpace(jobPublicID); jobPublicID != "" {
		extraData["gateway_job_id"] = jobPublicID
	}
	document := map[string]any{
		"prompt":     prompt,
		"client_id":  clientID,
		"extra_data": extraData,
	}
	if priority {
		// ComfyUI executes lower queue numbers first. Epoch microseconds preserve
		// FIFO among priority jobs while the negative band stays ahead of normal
		// ComfyUI sequence numbers.
		document["number"] = comfyPriorityQueueNumber(time.Now())
	}
	return document
}

func comfyPriorityQueueNumber(now time.Time) int64 {
	return comfyPriorityNumberBase + now.UTC().UnixMicro()
}

func (a *App) fetchGenerationStatus(ctx context.Context, promptID string, userID int64) (status generationStatus, err error) {
	started := time.Now()
	defer func() {
		a.observeServiceCall(ctx, dependencyComfyUI, "generation_status", started, err, false, "comfy_status_failed", "")
	}()
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/history/"+url.PathEscape(promptID))
	endpoint.RawQuery = ""
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), http.NoBody)
	if err != nil {
		return generationStatus{}, err
	}
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	response, err := (&http.Client{Timeout: 10 * time.Second, CheckRedirect: rejectUpstreamRedirect}).Do(request)
	if err != nil {
		return generationStatus{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return generationStatus{}, fmt.Errorf("history returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxGenerationHistory+1))
	if err != nil || len(body) > maxGenerationHistory {
		if err != nil {
			return generationStatus{}, err
		}
		return generationStatus{}, errors.New("ответ history слишком большой")
	}
	var history map[string]json.RawMessage
	if err := json.Unmarshal(body, &history); err != nil {
		return generationStatus{}, err
	}
	rawEntry, exists := history[promptID]
	status = generationStatus{PromptID: promptID, State: "queued", Message: "Генерация ожидает запуска"}
	if !exists {
		queued, running, position, total, queueErr := a.generationQueueState(ctx, promptID)
		if queueErr == nil {
			switch {
			case running:
				status.Known = true
				status.State, status.Message = "running", "ComfyUI начал выполнение workflow"
			case queued:
				status.Known = true
				status.QueuePosition, status.QueueTotal = position, total
				if position > 0 && total > 0 {
					status.Message = fmt.Sprintf("В очереди: %d из %d", position, total)
					if overview, overviewErr := a.generationQueueOverview(ctx); overviewErr == nil && overview.AverageTaskSeconds > 0 {
						status.EstimatedWaitSeconds = (position + overview.Running) * overview.AverageTaskSeconds
					}
				}
			}
		}
		return status, nil
	}
	status.Known = true
	var entry struct {
		Outputs map[string]json.RawMessage `json:"outputs"`
		Status  struct {
			StatusStr string            `json:"status_str"`
			Completed bool              `json:"completed"`
			Messages  []json.RawMessage `json:"messages"`
		} `json:"status"`
	}
	if err := json.Unmarshal(rawEntry, &entry); err != nil {
		return generationStatus{}, err
	}
	postprocess := false
	kreaProFinal := false
	postprocessMediaType := "image"
	if a.store != nil {
		job, lookupErr := a.store.GenerationJobByPromptID(ctx, promptID)
		if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
			return generationStatus{}, lookupErr
		}
		if lookupErr == nil && isPostprocessJob(job) {
			if job.UserID == nil || *job.UserID != userID {
				return generationStatus{}, errors.New("postprocess output owner mismatch")
			}
			postprocess = true
			if job.TemplateID == domain.PostprocessVideoTemplate {
				postprocessMediaType = "video"
			}
			// Color matching can emit intermediate previews. Only the terminal
			// allowlisted save node may become a managed result.
			entry.Outputs = postprocessFinalOutputs(entry.Outputs)
		}
		if lookupErr == nil && job.WorkflowID == kreaProPresetID {
			if job.UserID == nil || *job.UserID != userID {
				return generationStatus{}, errors.New("Krea2 Pro output owner mismatch")
			}
			kreaProFinal = true
			entry.Outputs = kreaProFinalOutputs(entry.Outputs)
		}
	}
	statusStr := strings.ToLower(strings.TrimSpace(entry.Status.StatusStr))
	if statusStr == "error" || statusStr == "failed" {
		status.State = "error"
		status.ErrorCode, status.Message = generationComfyFailure(promptID, entry.Status.Messages)
		return status, nil
	}
	outputs, err := parseGenerationOutputs(entry.Outputs)
	if err != nil {
		return generationStatus{}, err
	}
	if (postprocess || kreaProFinal) && (len(outputs) != 1 || outputs[0].Type != "output" || outputs[0].MediaType != postprocessMediaType) {
		outputs = nil
	}
	status.Outputs = outputs
	for _, output := range outputs {
		if a.store == nil {
			break
		}
		// Ownership is recorded only after ComfyUI confirms the output exists.
		_ = a.insertComfyOutputOwnerships(ctx, userID, []domain.ComfyOutputOwnership{{
			PromptID: promptID, Filename: output.Filename, Subfolder: output.Subfolder,
			StorageType: output.Type, MediaType: output.MediaType,
		}})
	}
	if kreaProFinal && (entry.Status.Completed || statusStr == "success") && len(outputs) != 1 {
		status.Outputs = nil
		status.State, status.Message = "error", "Ультра не вернула конечное изображение"
		return status, nil
	}
	if kreaProFinal && !entry.Status.Completed && statusStr != "success" {
		status.Outputs = nil
		status.State, status.Message = "running", "ComfyUI выполняет полный Ultra"
		return status, nil
	}
	if postprocess && (entry.Status.Completed || statusStr == "success") && len(outputs) != 1 {
		status.Outputs = nil
		status.State, status.Message = "error", "Постобработка не вернула единственный конечный файл"
		return status, nil
	}
	if postprocess && !entry.Status.Completed && statusStr != "success" {
		status.Outputs = nil
		status.State, status.Message = "running", "ComfyUI выполняет постобработку"
		return status, nil
	}
	if entry.Status.Completed || statusStr == "success" || len(outputs) > 0 {
		status.State, status.Message = "completed", "Готово"
		return status, nil
	}
	status.State, status.Message = "running", "ComfyUI выполняет workflow"
	return status, nil
}

func (a *App) generationQueueState(ctx context.Context, promptID string) (queued, running bool, position, total int, err error) {
	queue, err := a.fetchGenerationQueue(ctx)
	if err != nil {
		return false, false, 0, 0, err
	}
	for _, raw := range queue.Running {
		if comfyQueueItemPromptID(raw) == promptID {
			return false, true, 0, len(queue.Pending), nil
		}
	}
	for index, raw := range queue.Pending {
		if comfyQueueItemPromptID(raw) == promptID {
			return true, false, index + 1, len(queue.Pending), nil
		}
	}
	return false, false, 0, len(queue.Pending), nil
}

func (a *App) generationQueueOverview(ctx context.Context) (generationQueueOverview, error) {
	queue, err := a.fetchGenerationQueue(ctx)
	if err != nil {
		return generationQueueOverview{}, err
	}
	overview := generationQueueOverview{Running: len(queue.Running), Pending: len(queue.Pending)}
	if overview.Running > 0 {
		overview.CurrentTask = "ComfyUI выполняет текущую задачу"
	} else if overview.Pending > 0 {
		overview.CurrentTask = "ComfyUI готовится к следующей задаче"
	} else {
		overview.CurrentTask = "Очередь свободна"
	}
	if a.store != nil {
		if average, averageErr := a.store.AverageGenerationDuration(ctx); averageErr == nil && average > 0 {
			overview.AverageTaskSeconds = int(average.Round(time.Second).Seconds())
			overview.EstimatedWaitSeconds = (overview.Running + overview.Pending) * overview.AverageTaskSeconds
		}
	}
	return overview, nil
}

// releaseComfyMemoryIfIdle asks ComfyUI to unload loaded models only after the
// whole queue is empty. This keeps a completed quick generation from retaining
// RAM and VRAM, without interrupting another user's queued work.
func (a *App) releaseComfyMemoryIfIdle(ctx context.Context) bool {
	overview, err := a.generationQueueOverview(ctx)
	if err != nil {
		log.Printf("inspect ComfyUI queue before freeing memory: %v", err)
		return false
	}
	if overview.Running != 0 || overview.Pending != 0 {
		return false
	}

	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/free")
	endpoint.RawQuery = ""
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint.String(), bytes.NewBufferString(`{"unload_models":true,"free_memory":true}`))
	if err != nil {
		log.Printf("build ComfyUI memory-release request: %v", err)
		return false
	}
	request.Header.Set("Content-Type", "application/json")
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	response, err := (&http.Client{Timeout: 10 * time.Second, CheckRedirect: rejectUpstreamRedirect}).Do(request)
	if err != nil {
		log.Printf("free ComfyUI memory: %v", err)
		return false
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		log.Printf("free ComfyUI memory: upstream returned HTTP %d", response.StatusCode)
		return false
	}
	log.Printf("released idle ComfyUI model cache")
	return true
}

func (a *App) trimComfyWorkingSetIfIdle(ctx context.Context) {
	overview, err := a.generationQueueOverview(ctx)
	if err != nil || overview.Running != 0 || overview.Pending != 0 {
		return
	}
	result, err := a.systemMonitor.TrimComfyMemory(ctx)
	if err != nil {
		log.Printf("trim idle ComfyUI working set: %v", err)
		return
	}
	if result.Trimmed > 0 {
		log.Printf("trimmed idle ComfyUI working set for %d process(es)", result.Trimmed)
	} else if result.Message != "" {
		log.Printf("ComfyUI working set was not trimmed: %s", result.Message)
	}
}

func (a *App) observeComfyQueueForMemoryRelease(ctx context.Context) (int64, error) {
	overview, err := a.generationQueueOverview(ctx)
	if err != nil {
		return 0, err
	}
	busy := overview.Running != 0 || overview.Pending != 0
	a.comfyQueueMu.Lock()
	wasBusy := a.comfyQueueWasBusy
	a.comfyQueueWasBusy = busy
	a.comfyQueueMu.Unlock()
	if wasBusy && !busy {
		a.scheduleComfyMemoryRelease()
		return 1, nil
	}
	return 0, nil
}

func (a *App) scheduleComfyMemoryRelease() {
	if a.comfyMemorySlots == nil {
		return
	}
	select {
	case a.comfyMemorySlots <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-a.comfyMemorySlots }()
		for _, delay := range []time.Duration{8 * time.Second, 30 * time.Second} {
			time.Sleep(delay)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			released := a.releaseComfyMemoryIfIdle(ctx)
			cancel()
			if !released {
				continue
			}
			// /free wakes ComfyUI's main loop asynchronously. Let it unload model
			// references before Windows discards unused physical pages.
			time.Sleep(3 * time.Second)
			trimCtx, trimCancel := context.WithTimeout(context.Background(), 10*time.Second)
			a.trimComfyWorkingSetIfIdle(trimCtx)
			trimCancel()
		}
	}()
}

func (a *App) fetchGenerationQueue(ctx context.Context) (queue comfyQueueSnapshot, err error) {
	started := time.Now()
	defer func() {
		a.observeServiceCall(ctx, dependencyComfyUI, "queue", started, err, false, "comfy_queue_failed", "")
	}()
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/queue")
	endpoint.RawQuery = ""
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), http.NoBody)
	if err != nil {
		return comfyQueueSnapshot{}, err
	}
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	response, err := (&http.Client{Timeout: 5 * time.Second, CheckRedirect: rejectUpstreamRedirect}).Do(request)
	if err != nil {
		return comfyQueueSnapshot{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return comfyQueueSnapshot{}, fmt.Errorf("queue returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCapturedContent+1))
	if err != nil || len(body) > maxCapturedContent {
		if err != nil {
			return comfyQueueSnapshot{}, err
		}
		return comfyQueueSnapshot{}, errors.New("ответ queue слишком большой")
	}
	if err := json.Unmarshal(body, &queue); err != nil {
		return comfyQueueSnapshot{}, err
	}
	return queue, nil
}

func comfyQueueItemPromptID(raw json.RawMessage) string {
	var item []json.RawMessage
	if json.Unmarshal(raw, &item) != nil || len(item) < 2 {
		return ""
	}
	var promptID string
	_ = json.Unmarshal(item[1], &promptID)
	return promptID
}

func parseGenerationOutputs(nodes map[string]json.RawMessage) ([]generationOutput, error) {
	seen := map[string]struct{}{}
	var outputs []generationOutput
	_, hasPhotoMotionExport := nodes[miniMaxPhotoMotionExportID]
	for id, rawNode := range nodes {
		if hasPhotoMotionExport && id == miniMaxPhotoMotionLoopID {
			continue
		}
		var node map[string]json.RawMessage
		if err := json.Unmarshal(rawNode, &node); err != nil {
			continue
		}
		for kind, rawItems := range node {
			if kind != "images" && kind != "gifs" && kind != "videos" {
				continue
			}
			var items []struct {
				Filename  string `json:"filename"`
				Subfolder string `json:"subfolder"`
				Type      string `json:"type"`
				Format    string `json:"format"`
			}
			if json.Unmarshal(rawItems, &items) != nil {
				continue
			}
			for _, item := range items {
				if strings.TrimSpace(item.Filename) == "" {
					continue
				}
				if item.Type == "" {
					item.Type = "output"
				}
				mediaType := classifyComfyOutput(kind, item.Filename, item.Format)
				key := item.Filename + "\x00" + item.Subfolder + "\x00" + item.Type
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				query := url.Values{}
				query.Set("filename", item.Filename)
				query.Set("subfolder", item.Subfolder)
				query.Set("type", item.Type)
				query.Set("media_type", mediaType)
				outputs = append(outputs, generationOutput{Filename: item.Filename, Subfolder: item.Subfolder, Type: item.Type, MediaType: mediaType, URL: "/generate/output?" + query.Encode()})
			}
		}
	}
	sort.Slice(outputs, func(i, j int) bool { return outputs[i].Filename < outputs[j].Filename })
	return outputs, nil
}

func (a *App) handleGenerationOutput(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("filename"))
	subfolder := strings.TrimSpace(r.URL.Query().Get("subfolder"))
	storageType := strings.TrimSpace(r.URL.Query().Get("type"))
	mediaType := strings.TrimSpace(r.URL.Query().Get("media_type"))
	if name == "" || storageType != "output" && storageType != "temp" || mediaType != "image" && mediaType != "video" {
		http.NotFound(w, r)
		return
	}
	user := a.currentUser(r)
	ownerID, known, err := a.store.ComfyOutputOwner(r.Context(), name, subfolder, storageType)
	if err != nil {
		http.Error(w, "не удалось проверить доступ", http.StatusInternalServerError)
		return
	}
	if !known || ownerID != user.ID {
		http.NotFound(w, r)
		return
	}
	streamed, err := a.streamGenerationOutput(w, r, generationOutput{
		Filename: name, Subfolder: subfolder, Type: storageType, MediaType: mediaType,
	})
	if err != nil {
		if !streamed {
			http.Error(w, "результат временно недоступен", http.StatusBadGateway)
		} else {
			log.Printf("stream generation output %s: %v", name, err)
		}
		return
	}
}

func (a *App) handleGenerationLibraryMedia(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/generate/library/"), 10, 64)
	if err != nil || id <= 0 || a.store == nil || a.contentCipher == nil {
		http.NotFound(w, r)
		return
	}
	user := a.currentUser(r)
	media, err := a.store.ContentMediaByIDForUser(r.Context(), id, user.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	releaseDownload, acquired := acquireBoundedSlot(r.Context(), a.mediaDownloadSlots, 2*time.Second)
	if !acquired {
		http.Error(w, "слишком много одновременных загрузок", http.StatusTooManyRequests)
		return
	}
	defer releaseDownload()
	contentType, inline := safeAdminMediaType(media.MediaType, media.MIMEType)
	if !inline {
		http.NotFound(w, r)
		return
	}
	payload, err := a.materializeContentMedia(r.Context(), media)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errMediaMemoryBudget) {
			status = http.StatusTooManyRequests
		}
		http.Error(w, "результат временно недоступен", status)
		return
	}
	defer payload.Close()
	w.Header().Set("Content-Type", contentType)
	setGenerationDownloadDisposition(w, r, media.OriginalName)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, media.OriginalName, time.Time{}, payload)
}

// setGenerationDownloadDisposition explicitly starts a browser download when
// requested. Android Chrome then hands the file to Download Manager, which
// indexes it in MediaStore instead of leaving it only in the browser cache.
func setGenerationDownloadDisposition(w http.ResponseWriter, r *http.Request, name string) {
	if r.URL.Query().Get("download") != "1" {
		return
	}
	filename := path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if filename == "." || filename == "/" || filename == "" {
		filename = "generation-result"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
}

func (a *App) handleRecentGenerationLibrary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	user := a.currentUser(r)
	writeJSON(w, http.StatusOK, map[string]any{"media": a.recentGenerationMedia(r.Context(), user.ID)})
}

func (a *App) handleHideGenerationLibraryMedia(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}
	if !a.validCSRF(r) {
		http.Error(w, "проверка безопасности не пройдена", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("media_id")), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	user := a.currentUser(r)
	hidden, err := a.store.HideGenerationMediaForUser(r.Context(), id, user.ID)
	if err != nil {
		http.Error(w, "не удалось обновить галерею", http.StatusInternalServerError)
		return
	}
	if !hidden {
		http.NotFound(w, r)
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		writeJSON(w, http.StatusOK, map[string]any{"removed": true, "media_id": id})
		return
	}
	http.Redirect(w, r, "/gallery", http.StatusSeeOther)
}

func (a *App) streamGenerationOutput(w http.ResponseWriter, r *http.Request, output generationOutput) (streamed bool, operationErr error) {
	started := time.Now()
	var streamedBytes int64
	defer func() { a.observeMediaOperation("output_stream", streamedBytes, started, operationErr) }()
	releaseDownload, acquired := acquireBoundedSlot(r.Context(), a.mediaDownloadSlots, 2*time.Second)
	if !acquired {
		return false, errors.New("too many concurrent media downloads")
	}
	defer releaseDownload()
	releaseMemory, acquired := a.mediaByteLimiter().tryAcquire(1 << 20)
	if !acquired {
		return false, errMediaMemoryBudget
	}
	defer releaseMemory()
	endpoint := *a.cfg.ComfyUIUpstream
	// /view preserves the original media bytes and supports HTTP ranges. The
	// VideoHelperSuite preview route transcodes MP4 to WebM, which breaks the
	// filename/content-type contract used by the gallery and archive.
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/view")
	query := endpoint.Query()
	query.Set("filename", output.Filename)
	query.Set("subfolder", output.Subfolder)
	query.Set("type", output.Type)
	endpoint.RawQuery = query.Encode()
	requestCtx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), http.NoBody)
	if err != nil {
		return false, err
	}
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	for _, name := range []string{"Range", "If-Range"} {
		if value := strings.TrimSpace(r.Header.Get(name)); value != "" {
			request.Header.Set(name, value)
		}
	}
	response, err := (&http.Client{CheckRedirect: rejectUpstreamRedirect}).Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return false, fmt.Errorf("ComfyUI returned HTTP %d", response.StatusCode)
	}
	for _, name := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if value := strings.TrimSpace(response.Header.Get(name)); value != "" {
			w.Header().Set(name, value)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	setGenerationDownloadDisposition(w, r, output.Filename)
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(response.StatusCode)
	streamed = true
	buffer := make([]byte, 64<<10)
	streamedBytes, err = io.CopyBuffer(w, response.Body, buffer)
	clear(buffer)
	return streamed, err
}

type generationOutputArchive struct {
	File        *os.File
	path        string
	ContentType string
	Status      int
	SizeBytes   int64
	ContentHash string
}

func (archive *generationOutputArchive) Close() error {
	if archive == nil {
		return nil
	}
	var closeErr error
	if archive.File != nil {
		closeErr = archive.File.Close()
		archive.File = nil
	}
	if archive.path != "" {
		if removeErr := os.Remove(archive.path); closeErr == nil && removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			closeErr = removeErr
		}
		archive.path = ""
	}
	return closeErr
}

type limitedSpoolCapture struct {
	writer    io.Writer
	remaining int64
	truncated bool
}

func (capture *limitedSpoolCapture) Write(payload []byte) (int, error) {
	original := len(payload)
	if capture.remaining <= 0 {
		capture.truncated = capture.truncated || original > 0
		return original, nil
	}
	accepted := payload
	if int64(len(accepted)) > capture.remaining {
		accepted = accepted[:capture.remaining]
	}
	written, err := capture.writer.Write(accepted)
	capture.remaining -= int64(written)
	if err != nil {
		return written, err
	}
	if written != len(accepted) {
		return written, io.ErrShortWrite
	}
	if len(accepted) < original {
		capture.truncated = true
	}
	return original, nil
}

func readGenerationOutputArchive(reader io.Reader, archiveLimit, fingerprintLimit int64) ([]byte, int64, string, error) {
	if archiveLimit < 0 || fingerprintLimit <= 0 || archiveLimit > fingerprintLimit {
		return nil, 0, "", errors.New("invalid generation output limits")
	}
	digest := sha256.New()
	capture := newLimitedBuffer(int(archiveLimit))
	sizeBytes, err := io.Copy(io.MultiWriter(digest, &capture), io.LimitReader(reader, fingerprintLimit+1))
	if err != nil {
		return nil, 0, "", err
	}
	if sizeBytes > fingerprintLimit {
		return nil, sizeBytes, "", errors.New("generation output exceeds fingerprint limit")
	}
	body := capture.data
	if capture.truncated {
		body = nil
	}
	return body, sizeBytes, hex.EncodeToString(digest.Sum(nil)), nil
}

func spoolGenerationOutputArchive(reader io.Reader, directory string, archiveLimit, fingerprintLimit int64) (file *os.File, spoolPath string, sizeBytes int64, contentHash string, operationErr error) {
	if archiveLimit < 0 || fingerprintLimit <= 0 || archiveLimit > fingerprintLimit {
		return nil, "", 0, "", errors.New("invalid generation output limits")
	}
	createdFile, err := os.CreateTemp(directory, "gateway-media-archive-*")
	if err != nil {
		return nil, "", 0, "", fmt.Errorf("create generation archive spool: %w", err)
	}
	createdPath := createdFile.Name()
	file = createdFile
	spoolPath = createdPath
	cleanup := true
	defer func() {
		if !cleanup {
			return
		}
		_ = createdFile.Close()
		_ = os.Remove(createdPath)
		file = nil
		spoolPath = ""
	}()

	digest := sha256.New()
	capture := &limitedSpoolCapture{writer: createdFile, remaining: archiveLimit}
	sizeBytes, err = io.Copy(io.MultiWriter(digest, capture), io.LimitReader(reader, fingerprintLimit+1))
	if err != nil {
		return nil, "", 0, "", err
	}
	if sizeBytes > fingerprintLimit {
		return nil, "", sizeBytes, "", errors.New("generation output exceeds fingerprint limit")
	}
	contentHash = hex.EncodeToString(digest.Sum(nil))
	if capture.truncated {
		return nil, "", sizeBytes, contentHash, nil
	}
	if _, err := createdFile.Seek(0, io.SeekStart); err != nil {
		return nil, "", 0, "", fmt.Errorf("rewind generation archive spool: %w", err)
	}
	cleanup = false
	return file, spoolPath, sizeBytes, contentHash, nil
}

func (a *App) fetchGenerationOutputArchive(ctx context.Context, output generationOutput) (archive generationOutputArchive, operationErr error) {
	started := time.Now()
	defer func() { a.observeMediaOperation("archive_fetch", archive.SizeBytes, started, operationErr) }()
	releaseDownload, acquired := acquireBoundedSlot(ctx, a.mediaDownloadSlots, 2*time.Second)
	if !acquired {
		return generationOutputArchive{}, errors.New("too many concurrent media downloads")
	}
	defer releaseDownload()
	releaseMemory, acquired := a.mediaByteLimiter().tryAcquire(chunkedMediaMemoryReservation)
	if !acquired {
		return generationOutputArchive{}, errMediaMemoryBudget
	}
	defer releaseMemory()
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/view")
	query := endpoint.Query()
	query.Set("filename", output.Filename)
	query.Set("subfolder", output.Subfolder)
	query.Set("type", output.Type)
	endpoint.RawQuery = query.Encode()
	requestCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), http.NoBody)
	if err != nil {
		return generationOutputArchive{}, err
	}
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	response, err := (&http.Client{Timeout: 2 * time.Minute, CheckRedirect: rejectUpstreamRedirect}).Do(request)
	if err != nil {
		return generationOutputArchive{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return generationOutputArchive{}, fmt.Errorf("ComfyUI returned HTTP %d", response.StatusCode)
	}
	file, spoolPath, sizeBytes, contentHash, err := spoolGenerationOutputArchive(
		response.Body, a.mediaSpoolDir(), maxArchivedGenerationMedia, maxGenerationOutputFingerprint,
	)
	if err != nil {
		return generationOutputArchive{}, err
	}
	contentType := strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0])
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	archive = generationOutputArchive{
		File: file, path: spoolPath, ContentType: contentType, Status: response.StatusCode,
		SizeBytes: sizeBytes, ContentHash: contentHash,
	}
	return archive, nil
}

// fetchGenerationInputImage retrieves a previously validated, namespaced upload
// for the local vision assistant. The file remains inside the ComfyUI host.
func (a *App) fetchGenerationInputImage(ctx context.Context, value string) ([]byte, string, error) {
	normalized, err := normalizeComfyDataPath(value, false)
	if err != nil {
		return nil, "", err
	}
	endpoint := *a.cfg.ComfyUIUpstream
	endpoint.Path = singleJoiningSlash(endpoint.Path, "/view")
	query := endpoint.Query()
	query.Set("filename", path.Base(normalized))
	if folder := path.Dir(normalized); folder != "." {
		query.Set("subfolder", folder)
	}
	query.Set("type", "input")
	endpoint.RawQuery = query.Encode()
	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), http.NoBody)
	if err != nil {
		return nil, "", err
	}
	if a.cfg.ComfyUIUpstreamAuthHeader != "" {
		request.Header.Set("Authorization", a.cfg.ComfyUIUpstreamAuthHeader)
	}
	response, err := (&http.Client{Timeout: 20 * time.Second, CheckRedirect: rejectUpstreamRedirect}).Do(request)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, "", fmt.Errorf("ComfyUI returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 32<<20+1))
	if err != nil || len(body) > 32<<20 {
		return nil, "", errors.New("изображение превышает допустимый размер")
	}
	contentType := strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0])
	return body, contentType, nil
}

// resolveMiniMaxH3ReferenceDimensions applies the canvas profile to the
// requested reference or manual aspect.
func (a *App) resolveMiniMaxH3ReferenceDimensions(ctx context.Context, input *generationForm) error {
	if w, h := input.aiHubNativeMotionSize(); w != 0 {
		input.Width, input.Height = w, h
		return nil
	}
	quality := input.VideoQuality
	if quality == 0 {
		quality = miniMaxH3DefaultQuality
	}
	width, height := 0, 0
	sizing := miniMaxCanvasCurrent
	if input.isAIHub() {
		if input.AIHubMode == "carousel" {
			sizing = miniMaxCanvasLongSide
		}
	} else if input.usesMiniMaxBFS() && input.VideoBFSCanvas != "" {
		sizing = input.VideoBFSCanvas
	}
	source := input.miniMaxCanvasSource()
	videoSize := input.videoReferenceDisplay
	if (source == "video" || input.usesMiniMaxBFS()) && videoSize[0] == 0 {
		if err := a.withInputVideo(ctx, input.InputVideo, func(ctx context.Context, filename, mime string) error {
			var err error
			videoSize, err = probeVideoReferenceDisplaySize(ctx, filename, mime)
			return err
		}); err != nil {
			return err
		}
	}
	if input.usesMiniMaxBFS() && miniMaxBFSCompactProfile(sizing) {
		var err error
		input.Width, input.Height, err = miniMaxBFSCompactCanvas(videoSize, quality, sizing)
		return err
	}
	switch source {
	case "photo":
		body, _, err := a.fetchGenerationInputImage(ctx, input.InputImage)
		if err != nil {
			return errors.New("не удалось прочитать первый референс MiniMax H3")
		}
		width, height, err = generationImageDimensions(body)
		if err != nil {
			return errors.New("не удалось определить разрешение первого референса MiniMax H3")
		}
	case "video":
		width, height = videoSize[0], videoSize[1]
	default:
		var err error
		width, height, err = miniMaxH3CanvasAspect(input.VideoAspect, sizing == miniMaxCanvasLongSide)
		if err != nil {
			return err
		}
	}
	if input.VideoSwapDimensions {
		width, height = height, width
	}
	var err error
	input.Width, input.Height, err = miniMaxH3CanvasDimensions(width, height, quality, sizing)
	if err == nil && input.usesMiniMaxBFS() {
		if source == "video" && !input.VideoSwapDimensions && (input.Width > videoSize[0] || input.Height > videoSize[1]) {
			input.Width, input.Height = videoSize[0]-videoSize[0]%32, videoSize[1]-videoSize[1]%32
		}
		input.Width, input.Height, err = limitMiniMaxBFSCanvas(input.Width, input.Height, videoSize)
	}
	return err
}

func (input generationForm) miniMaxCanvasSource() string {
	if w, _ := input.aiHubNativeMotionSize(); w != 0 || !input.VideoUseSourceAspect {
		return ""
	}
	hasPhoto := strings.TrimSpace(input.InputImage) != ""
	hasVideo := strings.TrimSpace(input.InputVideo) != "" && (input.VideoMode == miniMaxH3ReferenceMode || input.VideoReferenceOnly)
	if input.isAIHub() {
		hasVideo = hasVideo && (input.AIHubMode == "" || input.AIHubMode == "video")
	}
	if hasVideo && (input.VideoAspectSource == "video" || !hasPhoto) {
		return "video"
	}
	if hasPhoto {
		return "photo"
	}
	return ""
}

func generationImageDimensions(body []byte) (int, int, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err == nil && config.Width > 0 && config.Height > 0 {
		return config.Width, config.Height, nil
	}
	if width, height, ok := webPImageDimensions(body); ok {
		return width, height, nil
	}
	return 0, 0, errors.New("неподдерживаемый формат изображения")
}

func webPImageDimensions(body []byte) (int, int, bool) {
	if len(body) < 30 || string(body[:4]) != "RIFF" || string(body[8:12]) != "WEBP" {
		return 0, 0, false
	}
	switch string(body[12:16]) {
	case "VP8X":
		width := 1 + int(body[24]) + int(body[25])<<8 + int(body[26])<<16
		height := 1 + int(body[27]) + int(body[28])<<8 + int(body[29])<<16
		return width, height, width > 0 && height > 0
	case "VP8 ":
		if body[23] != 0x9d || body[24] != 0x01 || body[25] != 0x2a {
			return 0, 0, false
		}
		width := int(body[26]) | int(body[27]&0x3f)<<8
		height := int(body[28]) | int(body[29]&0x3f)<<8
		return width, height, width > 0 && height > 0
	case "VP8L":
		if len(body) < 25 || body[20] != 0x2f {
			return 0, 0, false
		}
		bits := uint32(body[21]) | uint32(body[22])<<8 | uint32(body[23])<<16 | uint32(body[24])<<24
		width := int(bits&0x3fff) + 1
		height := int((bits>>14)&0x3fff) + 1
		return width, height, width > 0 && height > 0
	default:
		return 0, 0, false
	}
}

func (a *App) archiveGenerationOutputs(ctx context.Context, userID int64, outputs []generationOutput) error {
	if a.store == nil {
		return errors.New("generation archive store is unavailable")
	}
	var archiveErrors []error
	for _, output := range outputs {
		if err := a.archiveGenerationOutput(ctx, userID, output); err != nil {
			log.Printf("archive generation output %s: %v", output.Filename, err)
			archiveErrors = append(archiveErrors, fmt.Errorf("archive %s: %w", output.Filename, err))
		}
	}
	return errors.Join(archiveErrors...)
}

func (a *App) archiveGenerationOutput(ctx context.Context, userID int64, output generationOutput) error {
	archive, err := a.fetchGenerationOutputArchive(ctx, output)
	if err != nil {
		return err
	}
	defer archive.Close()
	if output.Type == "output" {
		err = a.store.ScheduleComfyOutputCleanup(ctx, domain.ComfyOutputCleanupTombstone{
			Filename: output.Filename, Subfolder: output.Subfolder, StorageType: output.Type,
			SizeBytes: archive.SizeBytes, ContentHash: archive.ContentHash,
		}, time.Now().Add(a.retentionPolicy().GenerationMedia))
		if err != nil {
			log.Printf("schedule generation output cleanup %s: %v", output.Filename, err)
		}
	}
	if a.contentCipher == nil || archive.File == nil {
		return nil
	}
	capture := &proxyContentCapture{
		userID: userID, service: "comfyui", mediaName: output.Filename,
		mediaSubfolder: output.Subfolder, mediaStorageType: output.Type,
		mediaType: output.MediaType, mimeType: archive.ContentType, isMedia: true,
		status: archive.Status,
	}
	return a.persistComfyMediaReader(ctx, capture, archive.File, archive.SizeBytes, archive.ContentHash)
}

func (a *App) rememberGeneration(promptID string, userID int64) {
	a.generationMu.Lock()
	defer a.generationMu.Unlock()
	if a.generationJobs == nil {
		a.generationJobs = make(map[string]*generationJob)
	}
	for id, job := range a.generationJobs {
		if time.Since(job.CreatedAt) > 2*time.Hour {
			delete(a.generationJobs, id)
		}
	}
	a.generationJobs[promptID] = &generationJob{UserID: userID, CreatedAt: time.Now(), Outputs: make(map[string]struct{})}
}

func (a *App) rememberGenerationOutputs(promptID string, outputs []generationOutput) []generationOutput {
	a.generationMu.Lock()
	defer a.generationMu.Unlock()
	job := a.generationJobs[promptID]
	if job == nil {
		return outputs
	}
	if job.Outputs == nil {
		job.Outputs = make(map[string]struct{})
	}
	newOutputs := make([]generationOutput, 0, len(outputs))
	for _, output := range outputs {
		key := output.Filename + "\x00" + output.Subfolder + "\x00" + output.Type
		if _, exists := job.Outputs[key]; exists {
			continue
		}
		job.Outputs[key] = struct{}{}
		newOutputs = append(newOutputs, output)
	}
	return newOutputs
}

func (a *App) forgetGenerationOutputs(promptID string, outputs []generationOutput) {
	a.generationMu.Lock()
	defer a.generationMu.Unlock()
	job := a.generationJobs[promptID]
	if job == nil || job.Outputs == nil {
		return
	}
	for _, output := range outputs {
		delete(job.Outputs, output.Filename+"\x00"+output.Subfolder+"\x00"+output.Type)
	}
}

// refreshTrackedGenerationStatuses reconciles every durable job independently
// of the browser and survives a Gateway restart while ComfyUI keeps working.
func (a *App) refreshTrackedGenerationStatuses(ctx context.Context) (int64, error) {
	if a.store == nil {
		return 0, nil
	}
	jobs, err := a.store.ListActiveGenerationJobs(ctx, 500)
	if err != nil {
		log.Printf("load active generation jobs: %v", err)
		return 0, err
	}
	now := time.Now()
	var processed int64
	var reconciliationErrors []error
	for _, job := range jobs {
		if ctx.Err() != nil {
			return processed, errors.Join(append(reconciliationErrors, ctx.Err())...)
		}
		processed++
		jobCtx := generationJobTraceContext(ctx, job)
		if job.BatchID != nil && job.State == domain.GenerationJobDraft && job.CancellationRequestedAt == nil {
			continue
		}
		if job.UserID == nil {
			a.failGenerationJob(jobCtx, job, "generation_owner_deleted", "Владелец задания удалён", errors.New("generation owner was deleted"))
			continue
		}
		if job.PromptID == "" {
			if job.SubmissionRejectedAt != nil && job.CancellationRequestedAt == nil {
				a.failGenerationJob(jobCtx, job, "comfy_submission_failed", "ComfyUI отклонил workflow", errors.New(job.ErrorMessage))
				continue
			}
			if job.CancellationRequestedAt != nil {
				if _, _, cancelErr := a.continueGenerationJobCancellation(jobCtx, job); cancelErr != nil {
					logGateway(jobCtx, slog.LevelError, "generation_job_cancellation_failed", "Failed to cancel generation job without prompt",
						"job_public_id", job.PublicID,
						"error", cancelErr,
					)
					reconciliationErrors = append(reconciliationErrors, fmt.Errorf("cancel %s: %w", job.PublicID, cancelErr))
				}
				continue
			}
			if job.DispatchQueuedAt != nil && job.SubmissionStartedAt == nil {
				continue
			}
			if isPostprocessJob(job) && job.SubmissionStartedAt == nil {
				if _, publishErr := a.resumePostprocessPublication(jobCtx, *job.UserID, job.RequestID); publishErr != nil {
					reconciliationErrors = append(reconciliationErrors, fmt.Errorf("publish postprocess %s: %w", job.PublicID, publishErr))
				}
				continue
			}
			recovered, found, recoverErr := a.recoverGenerationJobPrompt(jobCtx, job)
			if recoverErr != nil {
				logGateway(jobCtx, slog.LevelError, "generation_job_recovery_failed", "Failed to recover generation job prompt",
					"job_public_id", job.PublicID,
					"error", recoverErr,
				)
				reconciliationErrors = append(reconciliationErrors, fmt.Errorf("recover %s: %w", job.PublicID, recoverErr))
				continue
			}
			if !found {
				if job.SubmissionStartedAt == nil && now.Sub(job.StateChangedAt) > 2*time.Minute {
					if _, expireErr := a.expireGenerationJob(jobCtx, job, "ComfyUI не подтвердил запуск"); expireErr != nil {
						logGateway(jobCtx, slog.LevelError, "generation_job_expiration_failed", "Failed to expire unconfirmed generation job",
							"job_public_id", job.PublicID,
							"error", expireErr,
						)
						reconciliationErrors = append(reconciliationErrors, fmt.Errorf("expire unconfirmed %s: %w", job.PublicID, expireErr))
					}
				}
				continue
			}
			job = recovered
			jobCtx = generationJobTraceContext(jobCtx, job)
		}
		if projectionErr := a.ensureGenerationJobProjections(jobCtx, job); projectionErr != nil {
			logGateway(jobCtx, slog.LevelError, "generation_job_projection_failed", "Failed to ensure generation job projections",
				"job_public_id", job.PublicID,
				"error", projectionErr,
			)
			reconciliationErrors = append(reconciliationErrors, fmt.Errorf("project %s: %w", job.PublicID, projectionErr))
		}
		if job.CancellationRequestedAt != nil {
			if _, _, cancelErr := a.continueGenerationJobCancellation(jobCtx, job); cancelErr != nil {
				logGateway(jobCtx, slog.LevelError, "generation_job_cancellation_failed", "Failed to continue generation job cancellation",
					"job_public_id", job.PublicID,
					"error", cancelErr,
				)
				reconciliationErrors = append(reconciliationErrors, fmt.Errorf("continue cancellation %s: %w", job.PublicID, cancelErr))
			}
			continue
		}
		status, err := a.fetchGenerationStatus(jobCtx, job.PromptID, *job.UserID)
		if err != nil {
			logGateway(jobCtx, slog.LevelError, "generation_job_status_refresh_failed", "Failed to refresh ComfyUI generation job status",
				"job_public_id", job.PublicID,
				"error", err,
			)
			reconciliationErrors = append(reconciliationErrors, fmt.Errorf("refresh %s: %w", job.PublicID, err))
			continue
		}
		if !status.Known && now.Sub(job.StateChangedAt) > 5*time.Minute {
			if _, expireErr := a.expireGenerationJob(jobCtx, job, "Задание исчезло из очереди ComfyUI"); expireErr != nil {
				logGateway(jobCtx, slog.LevelError, "generation_job_expiration_failed", "Failed to expire missing generation job",
					"job_public_id", job.PublicID,
					"error", expireErr,
				)
				reconciliationErrors = append(reconciliationErrors, fmt.Errorf("expire lost %s: %w", job.PublicID, expireErr))
			}
			continue
		}
		updated, reconcileErr := a.reconcileGenerationJobStatus(jobCtx, job, status)
		if reconcileErr != nil {
			logGateway(jobCtx, slog.LevelError, "generation_job_reconcile_failed", "Failed to reconcile generation job",
				"job_public_id", job.PublicID,
				"error", reconcileErr,
			)
			reconciliationErrors = append(reconciliationErrors, fmt.Errorf("reconcile %s: %w", job.PublicID, reconcileErr))
			continue
		}
		if updated.State.Terminal() {
			a.generationMu.Lock()
			delete(a.generationJobs, updated.PromptID)
			a.generationMu.Unlock()
		}
	}
	return processed, errors.Join(reconciliationErrors...)
}

func (a *App) syncGenerationAuditState(ctx context.Context, userID int64, promptID, state string) {
	if a.store == nil {
		return
	}
	if state != "queued" && state != "running" && state != "completed" && state != "error" && state != "cancelled" {
		return
	}
	if err := a.store.SetGenerationVariantState(ctx, userID, promptID, state); err != nil {
		log.Printf("store generation variant state %s: %v", promptID, err)
	}
	if err := a.store.SetContentGenerationState(ctx, userID, promptID, state); err != nil {
		log.Printf("store content generation state %s: %v", promptID, err)
	}
}

func (a *App) generationOwned(ctx context.Context, promptID string, userID int64) (bool, error) {
	if a.store != nil {
		job, err := a.store.GenerationJobByPromptID(ctx, promptID)
		if err == nil {
			return job.UserID != nil && *job.UserID == userID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
	}
	a.generationMu.Lock()
	job := a.generationJobs[promptID]
	a.generationMu.Unlock()
	if job != nil {
		return job.UserID == userID, nil
	}
	if a.store == nil {
		return false, nil
	}
	return a.store.ContentEventOwnedByUser(ctx, "comfyui", promptID, userID)
}

func (a *App) validateGenerationImage(value string, userID int64) error {
	return a.validateGenerationAsset(value, userID, "фото")
}

func (a *App) validateGenerationAudio(value string, userID int64) error {
	return a.validateGenerationAsset(value, userID, "аудиореференс")
}

func (a *App) validateGenerationVideo(value string, userID int64) error {
	return a.validateGenerationAsset(value, userID, "видеореференс")
}

func (a *App) validateGenerationAsset(value string, userID int64, label string) error {
	normalized, err := normalizeComfyDataPath(value, false)
	if err != nil {
		return fmt.Errorf("некорректный %s", label)
	}
	ownNamespace := comfyUploadNamespace(a.comfyClientID(userID))
	if !strings.HasPrefix(normalized, ownNamespace+"/") {
		return fmt.Errorf("%s принадлежит другой сессии", label)
	}
	return nil
}

func (a *App) recordGenerationEvent(ctx context.Context, jobID, userID int64, promptID string, definition workflowDefinition, input generationForm) {
	if a.contentCipher == nil || a.store == nil {
		return
	}
	metadataFields := generationAuditMetadata(definition, input)
	metadata, _ := json.Marshal(metadataFields)
	promptCipher, err := a.contentCipher.Encrypt(input.Positive)
	if err != nil {
		log.Printf("generation prompt encryption: %v", err)
		return
	}
	negativeCipher, err := a.contentCipher.Encrypt(input.Negative)
	if err != nil {
		log.Printf("generation negative prompt encryption: %v", err)
		return
	}
	metadataCipher, err := a.contentCipher.Encrypt(string(metadata))
	if err != nil {
		log.Printf("generation metadata encryption: %v", err)
		return
	}
	var generationJobID *int64
	if jobID > 0 {
		generationJobID = &jobID
	}
	if _, err := a.store.InsertContentEvent(ctx, domain.ContentEventRecord{UserID: userID, GenerationJobID: generationJobID, CorrelationID: correlationIDFromContext(ctx), Service: "comfyui", Kind: "comfyui_prompt", ExternalID: promptID, Model: input.ModelName, GenerationState: "queued", PromptCipher: promptCipher, ResponseCipher: negativeCipher, MetadataCipher: metadataCipher, Sensitive: isSensitiveGeneration(input), ExpiresAt: time.Now().Add(a.retentionPolicy().AIContent)}); err != nil {
		log.Printf("store generation event: %v", err)
	}
}

func generationAuditMetadata(definition workflowDefinition, input generationForm) map[string]any {
	sensitive := isSensitiveGeneration(input)
	metadata := map[string]any{
		"workflow": definition.ID, "preset": input.PresetID, "model_family": input.ModelFamily,
		"model": input.ModelName, "width": input.Width, "height": input.Height,
		"steps": input.Steps, "cfg": input.CFG, "denoise": input.Denoise, "seed": input.Seed,
		"sampler": input.Sampler, "scheduler": input.Scheduler,
		"aspect_ratio": input.AspectRatio, "output_megapixels": input.OutputMegapixels,
		"base_megapixels": input.BaseMegapixels, "lora_strength": input.LoraStrength,
		"upscale_steps": input.UpscaleSteps, "upscale_denoise": input.UpscaleDenoise,
		"detail_steps": input.DetailSteps, "detail_denoise": input.DetailDenoise,
		"input_images":      input.imageCount(),
		"sensitive_content": sensitive,
	}
	if definition.ID == kreaRealixDefinitionID {
		metadata["krea_stage2_space"] = "latent"
		metadata["krea_realix_face"] = input.KreaRealixFace
		metadata["krea_realix_lut"] = input.KreaRealixLUT
		if seed, err := kreaRefineSeed(input); err == nil {
			metadata["krea_refine_seed"] = strconv.FormatInt(seed, 10)
		}
	}
	loras := make([]map[string]any, 0, maxGenerationLoraSlots)
	for index, name := range input.LoraNames {
		if strings.TrimSpace(name) == "" {
			continue
		}
		loras = append(loras, map[string]any{
			"slot": index + 1, "name": name,
			"model_strength": input.LoraModel[index], "clip_strength": input.LoraClip[index],
		})
	}
	if len(loras) > 0 {
		metadata["loras"] = loras
	}
	references := make([]map[string]any, 0, input.imageCount())
	for _, reference := range input.references() {
		item := map[string]any{
			"number": reference.Number,
			"role":   reference.Role,
			"source": reference.Source,
		}
		if reference.SourceID != "" {
			item["source_id"] = reference.SourceID
		}
		if reference.SourceName != "" {
			item["source_name"] = reference.SourceName
		}
		references = append(references, item)
	}
	if len(references) > 0 {
		metadata["references"] = references
	}
	switch definition.ID {
	case kreaProDefinitionID:
		settings, _ := parseKreaProSettings(input.KreaProSettings)
		kind, scale, _ := kreaProUpscaler(input)
		settings.Enabled["4046"], settings.Enabled["4150"] = false, kind == "relay"
		metadata["krea2_pro"] = map[string]any{"source": "Lonecat v26.3 full", "source_nodes": 332, "mode": input.KreaProMode, "upscaler": kind, "upscale": scale, "settings": settings, "step_swap": input.KreaUltraStepSwap, "cfg_low": input.KreaUltraLowCFG, "detail_amount": input.KreaUltraDetailAmount}
	case kreaUltraDefinitionID:
		metadata["krea2_ultra"] = map[string]any{
			"source": "Lonecat v26.3 core", "step_swap": input.KreaUltraStepSwap,
			"cfg_low": input.KreaUltraLowCFG, "detail_amount": input.KreaUltraDetailAmount,
			"speed_boost": input.KreaUltraSpeedBoost, "grow_at_step": input.KreaUltraGrowStep,
		}
	case "text-to-image-krea2":
		metadata["krea2_text"] = map[string]any{
			"base_megapixels": input.BaseMegapixels,
			"upscale":         map[string]any{"steps": input.UpscaleSteps, "denoise": input.UpscaleDenoise, "auto_denoise": input.UpscaleAutoDenoise, "sampler": input.UpscaleSampler},
			"sage_attention":  map[string]any{"enabled": input.KreaSageEnabled, "mode": input.KreaSageMode, "allow_compile": input.KreaSageAllowCompile, "fp16_accumulation": input.KreaFP16Accumulation},
			"detail":          map[string]any{"enabled": input.DetailEnabled, "steps": input.DetailSteps, "denoise": input.DetailDenoise, "cfg": input.DetailCFG, "sampler": input.DetailSampler, "scheduler": input.DetailScheduler},
			"color_transfer":  map[string]any{"enabled": input.ColorTransfer, "method": input.ColorMethod, "mode": input.ColorMode, "strength": input.ColorStrength},
			"image_filter": map[string]any{
				"enabled": input.ImageFilterEnabled, "brightness": input.ImageFilterBrightness, "contrast": input.ImageFilterContrast,
				"saturation": input.ImageFilterSaturation, "sharpness": input.ImageFilterSharpness, "blur": input.ImageFilterBlur,
				"gaussian_blur": input.ImageFilterGaussian, "edge_enhance": input.ImageFilterEdge, "detail_enhance": input.ImageFilterDetail,
				"levels": map[string]any{"black": input.ImageLevelBlack, "mid": input.ImageLevelMid, "white": input.ImageLevelWhite},
			},
		}
	case "image-to-image-krea2":
		metadata["krea2_edit"] = map[string]any{
			"preserve_original_size": input.PreserveOriginalSize, "reference_boost": input.ReferenceBoost, "grounding_pixels": input.GroundingPixels,
			"upscale":      map[string]any{"factor": input.UpscaleFactor, "steps": input.UpscaleSteps, "denoise": input.UpscaleDenoise, "cfg": input.UpscaleCFG, "sampler": input.UpscaleSampler, "scheduler": input.UpscaleScheduler},
			"post_denoise": map[string]any{"blur": input.PostDenoiseBlur, "edge": input.PostDenoiseEdge, "radius": input.PostDenoiseRadius, "strength": input.PostDenoiseStrength},
			"skin":         map[string]any{"preset": input.SkinPreset, "strength": input.SkinStrength, "coolness": input.SkinCoolness, "brightness": input.SkinBrightness, "rosy": input.SkinRosy, "evenness": input.SkinEvenness, "shadow_lift": input.SkinShadowLift, "smooth": input.SkinSmooth, "texture_preserve": input.SkinTexturePreserve, "saturation": input.SkinSaturation, "highlight_protect": input.SkinHighlightProtect, "mask_sensitivity": input.SkinMaskSensitivity, "mask_feather": input.SkinMaskFeather},
			"adjust":       map[string]any{"hue": input.AdjustHue, "saturation": input.AdjustSaturation, "brightness": input.AdjustBrightness, "contrast": input.AdjustContrast, "sharpness": input.AdjustSharpness},
			"lut":          map[string]any{"enabled": input.LUTEnabled, "name": input.LUTName, "strength": input.LUTStrength},
		}
	case "image-to-image-flux2":
		metadata["flux2_edit"] = map[string]any{
			"source_megapixels": input.SourceMegapixels, "preserve_original_size": input.PreserveOriginalSize,
			"frame":        map[string]any{"custom_size": input.EditUseCustomSize, "aspect": input.EditAspectPreset, "swap": input.EditSwapDimensions, "resize_method": input.EditResizeMethod, "proportion": input.EditProportion, "crop": input.EditCropLocation, "pad_color": input.EditPadColor, "max_longest_side": input.MaxLongestSide},
			"conditioning": map[string]any{"guidance": input.FluxGuidance, "detailer_steps": input.FluxDetailerSteps, "active_scale": input.FluxActiveScale, "token_whiten": input.FluxTokenWhiten, "norm_equalize": input.FluxNormEqualize},
			"upscale_mode": input.FluxUpscaleMode,
			"lut":          map[string]any{"enabled": input.LUTEnabled, "name": input.LUTName, "strength": input.LUTStrength},
		}
	case "minimax-h3-video":
		metadata["minimax_h3"] = map[string]any{
			"mode": input.VideoMode, "resolution": input.VideoResolution, "quality": input.VideoQuality,
			"aspect": input.VideoAspect, "source_aspect": input.VideoUseSourceAspect, "aspect_source": input.miniMaxCanvasSource(), "swap_dimensions": input.VideoSwapDimensions,
			"frame_fit":        map[string]any{"method": input.VideoResizeMethod, "proportion": input.VideoProportion, "crop": input.VideoCropLocation, "pad_color": input.VideoPadColor},
			"duration_seconds": input.VideoDurationSeconds, "reference_size": input.VideoReferenceSize,
			"video_reference": map[string]any{"attached": strings.TrimSpace(input.InputVideo) != "", "start": input.VideoReferenceStart, "duration": input.VideoReferenceDuration, "use_audio": input.VideoReferenceAudio},
			"steps":           input.VideoSteps, "turbo": input.VideoTurbo, "integrated_turbo": input.VideoIntegratedTurbo, "sampler": input.VideoSampler, "scheduler": input.VideoScheduler,
			"shift_video": input.VideoShiftVideo, "shift_audio": input.VideoShiftAudio,
			"sage_attention": input.VideoSageAttention, "clear_vram": input.VideoClearVRAM,
			"low_vram_attention":  map[string]any{"enabled": input.VideoLowVRAMAttention, "head_chunks": input.VideoLowVRAMHeadChunks},
			"chunk_feed_forward":  map[string]any{"enabled": input.VideoChunkFeedForward, "chunks": input.VideoChunkFFChunks, "threshold": input.VideoChunkFFThreshold},
			"memory_optimization": map[string]any{"enabled": input.VideoMemoryOptimize, "mlp": input.VideoMemoryMLP, "chunk_rows": input.VideoMemoryChunkRows, "precision": input.VideoMemoryPrecision, "qkv_streaming": input.VideoMemoryQKV, "attention_memory": input.VideoMemoryAttention},
			"aimdo_residency":     map[string]any{"enabled": input.VideoAIMDOEnabled, "residency": input.VideoAIMDOResidency},
			"sparse_attention":    map[string]any{"enabled": input.VideoSparseAttention, "budget": input.VideoSparseBudget, "early_schedule": input.VideoSparseSchedule, "early_steps": input.VideoSparseEarlyStep, "early_kv": input.VideoSparseEarlyKV, "late_steps": input.VideoSparseLateStep, "late_kv": input.VideoSparseLateKV, "backend": input.VideoSparseBackend},
			"rife":                map[string]any{"enabled": input.VideoRIFEEnabled, "engine": input.VideoInterpolationEngine, "checkpoint": input.VideoRIFECheckpoint, "multiplier": input.VideoRIFEMultiplier, "fast_mode": input.VideoRIFEFastMode, "ensemble": input.VideoRIFEEnsemble, "dtype": input.VideoRIFEDtype, "compile": input.VideoRIFECompile, "batch_size": input.VideoRIFEBatchSize},
			"rtx":                 map[string]any{"enabled": input.VideoRTXEnabled, "scale": input.VideoRTXScale, "quality": input.VideoRTXQuality},
			"v12_post":            input.VideoV12Post,
			"v12_detailer":        input.VideoV12Detailer,
			"v12_face":            input.VideoV12Face,
			"v12_audio_sync":      input.VideoV12AudioSync,
			"v12_refmods_count":   miniMaxV12RefModCount(input),
			"color_match":         map[string]any{"enabled": input.VideoColorMatch, "method": input.VideoColorMethod, "strength": input.VideoColorStrength},
			"sharpen":             map[string]any{"enabled": input.VideoSharpenEnabled, "method": input.VideoSharpenMethod, "strength": input.VideoSharpenStrength, "radius": input.VideoSharpenRadius, "threshold": input.VideoSharpenThreshold, "iterations": input.VideoSharpenIterations},
			"audio_start":         input.VideoAudioStart, "output_crf": input.VideoOutputCRF, "filename": input.VideoFilename,
		}
		if input.VideoV12Detailer {
			metadata["minimax_h3"].(map[string]any)["v12_detailer_quality"] = input.miniMaxDetailerQuality()
		}
		if input.usesMiniMaxBFS() {
			video := metadata["minimax_h3"].(map[string]any)
			video["bfs_mode"], video["turbo"] = input.VideoBFSMode, input.VideoBFSTurbo
			video["bfs_canvas"] = input.VideoBFSCanvas
			if input.VideoBFSTurbo {
				video["steps"] = 8
			}
			video["duration_seconds"] = float64(input.VideoReferenceOutputFrames) / miniMaxH3VideoFPS
			video["duration_source"] = "video_reference"
			video["output_frames"] = input.VideoReferenceOutputFrames
		}
	}
	if input.VideoLongEnabled && input.TemplateID == "minimax-h3-video" && !input.isAIHub() {
		if video, ok := metadata["minimax_h3"].(map[string]any); ok {
			video["duration_seconds"] = input.VideoLongParts * miniMaxLongPartSeconds
			video["output_frames"] = input.VideoLongParts * miniMaxLongPartSeconds * miniMaxH3VideoFPS
			video["long_video"] = map[string]any{"parts": input.VideoLongParts, "part_seconds": miniMaxLongPartSeconds, "context_frames": input.VideoLongContext, "transition": input.VideoLongTransition}
		}
	}
	if input.isAIHub() && input.AIHubMatchDuration && input.AIHubOutputFrames > 0 {
		if video, ok := metadata["minimax_h3"].(map[string]any); ok {
			video["duration_seconds"] = float64(input.AIHubOutputFrames) / 24
			video["duration_source"] = "video_reference"
			video["output_frames"] = input.AIHubOutputFrames
		}
	}
	if input.PresetID == aiHubMotionWorkflowID {
		control := "rgb"
		if input.AIHubTask == aiHubPoseTask {
			control = input.aiHubMotionControlKind()
		} else if input.AIHubMotionSplit {
			control = "split_rgb"
		}
		width, height := aiHubBaseDimensions(input)
		metadata["h3_motion"] = map[string]any{
			"control": control, "width": width, "height": height, "first_frame_from_photo_2": input.AIHubMotionAnchor,
		}
	}
	if input.VideoMatchReferenceDuration && input.VideoReferenceOutputFrames > 0 {
		if video, ok := metadata["minimax_h3"].(map[string]any); ok {
			video["duration_seconds"] = float64(input.VideoReferenceOutputFrames) / miniMaxH3VideoFPS
			video["duration_source"] = "video_reference"
			video["output_frames"] = input.VideoReferenceOutputFrames
		}
	}
	if input.AssistantRequested {
		metadata["prompt_assistant"] = map[string]any{
			"requested": true, "applied": input.AssistantApplied, "decision": input.AssistantAction, "template": input.AssistantTemplate,
			"think": input.AssistantThink, "original_prompt": input.AssistantOriginal, "suggestion": input.AssistantSuggestion,
		}
	}
	return metadata
}

func validComfyPromptID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if (char < 'a' || char > 'f') && (char < 'A' || char > 'F') && (char < '0' || char > '9') && char != '-' && char != '_' {
			return false
		}
	}
	return true
}

func writeGenerationError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
