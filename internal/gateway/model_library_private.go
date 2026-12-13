package gateway

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/modelmanager"
)

func modelPrivateRootsMatch(catalogRoot, inspectedRoot string) bool {
	normalize := func(root string) string {
		root = strings.TrimRight(strings.ReplaceAll(root, "\\", "/"), "/")
		if _, err := modelmanager.LoraRelativePath(root, root+"/identity-check.safetensors"); err != nil {
			return ""
		}
		if strings.Contains(root, "/../") || strings.HasSuffix(root, "/..") || strings.Contains(root, "/./") || strings.HasSuffix(root, "/.") {
			return ""
		}
		return strings.ToLower(root)
	}
	a, b := normalize(catalogRoot), normalize(inspectedRoot)
	return a != "" && a == b
}

// A shared model card is not an authorization credential. Resolve exactly one
// verified training owned by this user, for the selected file rather than group.
func uniqueModelPrivateTraining(owner int64, token modelLibraryToken, root string, items []modelmanager.Item, jobs []domain.LoraTrainingJob) (domain.LoraTrainingJob, bool) {
	var result domain.LoraTrainingJob
	if token.Kind != "loras" || token.Path == "" || token.Size <= 0 {
		return result, false
	}
	hash, err := hex.DecodeString(token.SHA256)
	if err != nil || len(hash) != 32 {
		return result, false
	}
	var selected modelmanager.Item
	count := 0
	for _, item := range items {
		if item.Path == token.Path && strings.EqualFold(item.Hash, token.SHA256) && item.Size == token.Size {
			selected = item
			count++
		}
	}
	if count != 1 {
		return result, false
	}
	count = 0
	for _, job := range jobs {
		if ownTrainedLora(selected, root, trainedLoraIdentities(owner, []domain.LoraTrainingJob{job})) {
			result = job
			count++
		}
	}
	return result, count == 1
}

func (a *App) resolveModelPrivateTraining(ctx context.Context, user *User, token modelLibraryToken) (domain.LoraTrainingJob, bool) {
	if user == nil || a.store == nil || a.loraTraining == nil || !a.loraTraining.Configured() || !taskAccessScope(user).Training {
		return domain.LoraTrainingJob{}, false
	}
	client := a.modelManager()
	settings, err := client.Settings(ctx)
	if err != nil {
		return domain.LoraTrainingJob{}, false
	}
	items, err := allModelCatalogItems(ctx, client, "loras", "", "", false)
	if err != nil {
		return domain.LoraTrainingJob{}, false
	}
	jobs, err := a.store.CompletedLoraTrainingJobsByUser(ctx, user.ID)
	if err != nil {
		return domain.LoraTrainingJob{}, false
	}
	job, ok := uniqueModelPrivateTraining(user.ID, token, settings.LoraRoot, items, jobs)
	if !ok || job.AgentJobID == "" {
		return domain.LoraTrainingJob{}, false
	}
	inspection, err := a.loraTraining.InspectArtifact(ctx, job.AgentJobID, []string{})
	if err != nil || !loraInspectionMatches(job, inspection) || !modelPrivateRootsMatch(settings.LoraRoot, inspection.LoraRoot) || inspection.CheckedAt.Before(time.Now().Add(-2*time.Minute)) || inspection.CheckedAt.After(time.Now().Add(30*time.Second)) {
		return domain.LoraTrainingJob{}, false
	}
	return job, true
}

func (a *App) handleModelPrivateReview(w http.ResponseWriter, r *http.Request, user *User, action string) {
	w.Header().Set("Cache-Control", "private, no-store")
	if action != "training-preview" && !a.cfg.LoraPrivateSelectionEnabled {
		http.Error(w, "Приватный просмотр пока недоступен.", http.StatusServiceUnavailable)
		return
	}
	if (action == "private-description" && r.Method != http.MethodPost) || (action != "private-description" && r.Method != http.MethodGet) {
		http.Error(w, "Метод не поддерживается.", http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()
	if len(query) != 1 || len(query["token"]) != 1 {
		http.NotFound(w, r)
		return
	}
	token, err := a.readModelToken(query.Get("token"), "item", user.ID)
	if err != nil || token.Kind != "loras" {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	job, ok := a.resolveModelPrivateTraining(ctx, user, token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if action == "training-preview" {
		a.serveLoraTrainingPreview(w, r.WithContext(ctx), user, job)
		return
	}
	copy := r.Clone(ctx)
	urlCopy := *r.URL
	copy.URL = &urlCopy
	copy.URL.Path = "/api/lora-training/private-review/" + job.PublicID
	if action == "private-preview" {
		copy.URL.Path += "/preview"
	}
	if action == "private-description" {
		copy.URL.Path += "/description"
	}
	copy.URL.RawQuery = ""
	serveLoraPrivateReview(w, copy, user.ID, privateReviewOps{load: a.loadLoraPrivateReview, approve: a.store.ApproveLoraPrivateReview, saveDescription: a.savePrivateReviewDescription, csrf: a.validCSRF})
}
