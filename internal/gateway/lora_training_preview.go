package gateway

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

type trainingFrameReader interface {
	Status(context.Context, string) (loratraining.JobStatus, error)
	ComparisonFrame(context.Context, string, int, int) ([]byte, error)
}

func finalTrainingFrame(ctx context.Context, agent trainingFrameReader, job domain.LoraTrainingJob) []byte {
	status, err := agent.Status(ctx, job.AgentJobID)
	if err != nil || status.ID != job.AgentJobID || status.GatewayJobID != job.PublicID || status.ProfileID != job.ProfileID ||
		status.State != "completed" || status.ExecutionUnconfirmed || job.MaxTrainSteps <= 0 {
		return nil
	}
	// Inventory can outlive an individual file. Try every distinct final
	// case, never a nearby step or an unlisted file.
	var cases [5]bool
	for _, frame := range status.ComparisonFrames {
		if frame.Step == job.MaxTrainSteps && frame.Case > 0 && frame.Case < len(cases) {
			cases[frame.Case] = true
		}
	}
	for i, present := range cases {
		if present && ctx.Err() == nil {
			if data, err := agent.ComparisonFrame(ctx, job.AgentJobID, i, job.MaxTrainSteps); err == nil {
				return data
			}
		}
	}
	return nil
}

func (a *App) serveLoraTrainingPreview(w http.ResponseWriter, r *http.Request, user *User, job domain.LoraTrainingJob) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	scope := taskAccessScope(user)
	if !scope.Training || user.Disabled || user.AccountExpiresAt.Valid && !user.AccountExpiresAt.Time.After(time.Now()) ||
		job.UserID == nil || *job.UserID != scope.UserID || job.State != domain.LoraTrainingCompleted {
		http.NotFound(w, r)
		return
	}
	if job.AgentJobID != "" && a.loraTraining != nil && a.loraTraining.Configured() {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		data := finalTrainingFrame(ctx, a.loraTraining, job)
		cancel()
		if len(data) > 0 {
			defer clear(data)
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = w.Write(data)
			return
		}
	}
	p, err := a.store.TaskPreview(r.Context(), scope, "lora_training", job.PublicID)
	if err != nil {
		a.taskThumbnailError(w, r, err)
		return
	}
	if p.MediaType != "verification" || p.MediaID <= 0 || a.contentCipher == nil {
		http.NotFound(w, r)
		return
	}
	a.serveTaskThumbnail(w, r, scope.UserID, taskThumbnailIdentity{kind: "lora_training", id: job.PublicID, reference: taskPreviewReference("lora_training", p)})
}
