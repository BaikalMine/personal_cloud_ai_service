package gateway

import (
	"context"
	"database/sql"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ai-access-gateway/internal/domain"
)

const loraComparisonPreviewPrefix = "/api/lora-training/version-comparison-preview/"

var comparisonPreviewSourceID = regexp.MustCompile("^[A-Za-z0-9_-]{1,96}$")

func comparisonPreviewInput(form url.Values) (domain.LoraVersionComparisonPlan, error) {
	bad := domain.ErrLoraVersionComparison
	if len(form) != 5 || len(form["csrf"]) != 1 || len(form["weight"]) != 1 || len(form["prompt"]) != len(form["seed"]) || len(form["prompt"]) > 10 {
		return domain.LoraVersionComparisonPlan{}, bad
	}
	plan := domain.LoraVersionComparisonPlan{Version: 1, VersionIDs: form["version_id"], Weight: form.Get("weight")}
	for i, p := range form["prompt"] {
		plan.Cases = append(plan.Cases, domain.LoraVersionComparisonCase{Prompt: p, Seed: form["seed"][i]})
	}
	return domain.NormalizeLoraVersionComparisonPlan(plan)
}

// Input must come from the owner-bound, provenance-checked inventory. Expose no file references.
func previewVersionsVerified(ids []string, inventory checkpointVersionsResponse) bool {
	if len(ids) < 2 {
		return false
	}
	versions := map[string]string{}
	for _, v := range inventory.Versions {
		if v.State == "verified" && v.Step > 0 && v.LoraFileIdentity.Valid() {
			versions["step"+strconv.Itoa(v.Step)] = v.SHA256
		}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		sha := strings.ToLower(versions[id])
		if sha == "" || seen[sha] {
			return false
		}
		seen[sha] = true
	}
	return true
}

func (a *App) handleLoraVersionComparisonPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	reject := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		reject(405, "method_not_allowed")
		return
	}
	user := a.currentUser(r)
	if user == nil || user.ID <= 0 || user.Disabled || user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) {
		reject(401, "authentication_required")
		return
	}
	scope := taskAccessScope(user)
	if !scope.Training {
		reject(403, "training_access_denied")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, loraComparisonPreviewPrefix)
	if !comparisonPreviewSourceID.MatchString(id) || r.URL.RawQuery != "" {
		reject(400, "invalid_source")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" {
		reject(415, "invalid_content_type")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err = r.ParseForm(); err != nil {
		reject(400, "invalid_plan")
		return
	}
	if !a.validCSRF(r) {
		reject(403, "csrf_failed")
		return
	}
	plan, err := comparisonPreviewInput(r.PostForm)
	if err != nil {
		reject(400, "invalid_plan")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	job, err := a.store.LoraTrainingJobByPublicID(ctx, id, scope.UserID, false)
	if errors.Is(err, sql.ErrNoRows) {
		reject(404, "job_not_found")
		return
	}
	if err != nil {
		reject(503, "inventory_unavailable")
		return
	}
	if job.State != domain.LoraTrainingCompleted || job.AgentJobID == "" || a.loraTraining == nil || !a.loraTraining.Configured() {
		reject(409, "versions_unavailable")
		return
	}
	inventory, err := readCheckpointVersions(ctx, a.loraTraining, job)
	if err != nil || !previewVersionsVerified(plan.VersionIDs, inventory) {
		reject(409, "versions_unavailable")
		return
	}
	members, err := plan.Members()
	if err != nil {
		reject(400, "invalid_plan")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": "preview_only", "plan": plan, "members": members, "count": len(members)})
}
