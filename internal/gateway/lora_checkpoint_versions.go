package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

type checkpointVersionsAgent interface {
	Status(context.Context, string) (loratraining.JobStatus, error)
	InspectCheckpoints(context.Context, string) (loratraining.CheckpointsResponse, error)
}

type checkpointVersion struct {
	Step int `json:"step"`
	domain.LoraFileIdentity
	State string `json:"state"`
}

type checkpointVersionsResponse struct {
	JobID      string                             `json:"job_id"`
	Versions   []checkpointVersion                `json:"versions"`
	Comparison *loratraining.CheckpointComparison `json:"comparison,omitempty"`
	Frames     []loratraining.CheckpointFrame     `json:"frames,omitempty"`
	FrameTotal int                                `json:"frame_total,omitempty"`
	FinalStep  int                                `json:"final_step,omitempty"`
}

func readCheckpointVersions(ctx context.Context, agent checkpointVersionsAgent, job domain.LoraTrainingJob) (checkpointVersionsResponse, error) {
	result := checkpointVersionsResponse{JobID: job.PublicID, Versions: []checkpointVersion{}}
	status, err := agent.Status(ctx, job.AgentJobID)
	if err != nil || status.ID != job.AgentJobID || status.GatewayJobID != job.PublicID || status.ProfileID != job.ProfileID {
		return result, errors.New("invalid source job status")
	}
	if (job.Provenance != nil && job.Provenance.GatewayJobID != job.PublicID) || (status.Provenance != nil && status.Provenance.GatewayJobID != job.PublicID) {
		return result, errors.New("invalid source provenance")
	}
	if _, err := domain.MergeLoraProvenance(job.Provenance, status.Provenance); err != nil || job.Provenance != nil && job.Provenance.Validate() != nil {
		return result, errors.New("invalid source provenance")
	}
	if len(status.Checkpoints) > 3 {
		return result, errors.New("invalid checkpoint inventory")
	}
	seen := make(map[int]bool)
	for _, cp := range status.Checkpoints {
		if cp.Step <= 0 || cp.Step >= job.MaxTrainSteps || !cp.LoraFileIdentity.Valid() || cp.Name != fmt.Sprintf("%s-step%08d.safetensors", job.OutputName, cp.Step) || seen[cp.Step] {
			return result, errors.New("invalid checkpoint inventory")
		}
		seen[cp.Step] = true
		result.Versions = append(result.Versions, checkpointVersion{Step: cp.Step, LoraFileIdentity: cp.LoraFileIdentity, State: "unavailable"})
	}
	if !status.ExecutionUnconfirmed && len(result.Versions) != 0 {
		variants := len(result.Versions) + 1
		total := status.ComparisonFrameTotal
		if total >= variants && total <= variants*4 && total%variants == 0 && len(status.ComparisonFrames) <= total {
			result.FrameTotal, result.FinalStep = total, job.MaxTrainSteps
			keys := make(map[[2]int]bool)
			for _, frame := range status.ComparisonFrames {
				key := [2]int{frame.Case, frame.Step}
				if frame.Case < 1 || frame.Case > total/variants || !seen[frame.Step] && frame.Step != job.MaxTrainSteps || keys[key] {
					return result, errors.New("invalid comparison frame inventory")
				}
				keys[key] = true
			}
			result.Frames = status.ComparisonFrames
		}
	}
	if len(result.Versions) == 0 || !status.Terminal() || status.ExecutionUnconfirmed || status.CheckpointRecoveryRequired {
		return result, nil
	}
	inspection, err := agent.InspectCheckpoints(ctx, job.AgentJobID)
	if err != nil || inspection.ProtocolVersion != loratraining.CheckpointsProtocol || inspection.JobID != job.AgentJobID || len(inspection.Checkpoints) != len(result.Versions) {
		return result, nil
	}
	states := make(map[int]string, len(inspection.Checkpoints))
	for _, cp := range inspection.Checkpoints {
		if _, duplicate := states[cp.Step]; duplicate || (cp.State != "verified" && cp.State != "missing" && cp.State != "changed" && cp.State != "unavailable") {
			return result, nil
		}
		found := false
		for _, version := range result.Versions {
			if version.Step == cp.Step && version.LoraFileIdentity == cp.LoraFileIdentity {
				found = true
				break
			}
		}
		if !found {
			return result, nil
		}
		states[cp.Step] = cp.State
	}
	for i := range result.Versions {
		result.Versions[i].State = states[result.Versions[i].Step]
	}
	if status.CheckpointComparison != nil && status.State == "completed" && job.State == domain.LoraTrainingCompleted {
		result.Comparison = &loratraining.CheckpointComparison{State: "unavailable"}
		if status.CheckpointComparison.State == "failed" {
			result.Comparison.State = "failed"
		} else if status.CheckpointComparison.State == "completed" && status.Provenance != nil && status.Provenance.Artifact != nil && job.Provenance != nil && job.Provenance.Artifact != nil && *status.Provenance.Artifact == *job.Provenance.Artifact {
			weights := make(map[int]string, len(result.Versions)+1)
			for _, version := range result.Versions {
				weights[version.Step] = version.SHA256
			}
			weights[job.MaxTrainSteps] = job.Provenance.Artifact.SHA256
			if validCheckpointComparison(status.CheckpointComparison.Items, weights, job.MaxTrainSteps) {
				result.Comparison = status.CheckpointComparison
			}
		}
	}
	return result, nil
}

func validCheckpointComparison(items []loratraining.CheckpointAssessment, weights map[int]string, finalStep int) bool {
	if len(weights) < 2 || len(items) == 0 || len(items)%len(weights) != 0 || len(items)/len(weights) > 4 {
		return false
	}
	for i := 0; i < len(items); i += len(weights) {
		seed, err := strconv.ParseUint(items[i].Seed, 10, 32)
		if err != nil || strconv.FormatUint(seed, 10) != items[i].Seed {
			return false
		}
		previous := 0
		for _, item := range items[i : i+len(weights)] {
			if item.Case != i/len(weights)+1 || item.Step <= previous || weights[item.Step] == "" || item.SHA256 != weights[item.Step] || item.Final != (item.Step == finalStep) || item.Seed != items[i].Seed ||
				!loratraining.ValidCheckpointAssessmentText(item.FaceSimilarity) || !loratraining.ValidCheckpointAssessmentText(item.PromptAdherence) {
				return false
			}
			previous = item.Step
		}
	}
	return true
}

func (a *App) handleLoraCheckpointVersions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}
	user := a.currentUser(r)
	if user == nil || user.ID <= 0 || user.Disabled || user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication_required"})
		return
	}
	scope := taskAccessScope(user)
	if !scope.Training {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "training_access_denied"})
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/lora-training/checkpoint-versions/"), "/")
	id := parts[0]
	caseIndex, step := 0, 0
	isFrame := len(parts) == 4 && parts[1] == "frames"
	isPreview := len(parts) == 2 && parts[1] == "preview"
	if isFrame {
		caseIndex, _ = strconv.Atoi(parts[2])
		step, _ = strconv.Atoi(parts[3])
	}
	if id == "" || len(id) > 96 || strings.IndexFunc(id, func(ch rune) bool {
		return !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_')
	}) >= 0 || r.URL.RawQuery != "" || (len(parts) != 1 && !isPreview && (!isFrame || caseIndex < 1 || caseIndex > 4 || step < 1 || step > 5000)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_job_id"})
		return
	}
	job, err := a.store.LoraTrainingJobByPublicID(r.Context(), id, scope.UserID, false)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "job_not_found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "versions_unavailable"})
		return
	}
	if isPreview {
		a.serveLoraTrainingPreview(w, r, user, job)
		return
	}
	if job.AgentJobID == "" {
		if isFrame {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, checkpointVersionsResponse{JobID: job.PublicID, Versions: []checkpointVersion{}})
		return
	}
	if a.loraTraining == nil || !a.loraTraining.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "versions_unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if isFrame {
		status, statusErr := a.loraTraining.Status(ctx, job.AgentJobID)
		if statusErr != nil || status.ID != job.AgentJobID || status.GatewayJobID != job.PublicID || status.ProfileID != job.ProfileID || status.ExecutionUnconfirmed {
			http.NotFound(w, r)
			return
		}
		data, err := a.loraTraining.ComparisonFrame(ctx, job.AgentJobID, caseIndex, step)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
		return
	}
	result, err := readCheckpointVersions(ctx, a.loraTraining, job)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "versions_unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}
