package trainingagent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"ai-access-gateway/internal/loratraining"
)

func (controller *Controller) InspectCheckpoints(ctx context.Context, id string) (loratraining.CheckpointsResponse, error) {
	checkpointAccessMu.RLock()
	defer checkpointAccessMu.RUnlock()
	if err := controller.acquireStorageRead(ctx); err != nil {
		return loratraining.CheckpointsResponse{}, err
	}
	defer controller.storageMu.RUnlock()
	record := controller.record(id)
	if record == nil {
		return loratraining.CheckpointsResponse{}, os.ErrNotExist
	}
	if !record.Status.Terminal() || record.Status.ExecutionUnconfirmed || record.Status.CheckpointRecoveryRequired {
		return loratraining.CheckpointsResponse{}, ErrJobNotTerminal
	}
	result := loratraining.CheckpointsResponse{ProtocolVersion: loratraining.CheckpointsProtocol, JobID: id, Checkpoints: make([]loratraining.CheckpointInspection, 0, len(record.Status.Checkpoints))}
	if len(record.Status.Checkpoints) > 3 || (len(record.Status.Checkpoints) > 0 && (!record.Spec.SaveCheckpoints || record.Spec.MaxSteps < 100 || record.Spec.MaxSteps > 5000 || !outputNamePattern.MatchString(record.Spec.OutputName))) {
		return loratraining.CheckpointsResponse{}, errors.New("invalid checkpoint inventory")
	}
	seen := make(map[string]bool)
	for _, cp := range record.Status.Checkpoints {
		key := strings.ToLower(cp.Name)
		if cp.Step <= 0 || cp.Step >= record.Spec.MaxSteps || cp.Step%checkpointInterval(record.Spec.MaxSteps) != 0 || cp.Name != fmt.Sprintf("%s-step%08d.safetensors", record.Spec.OutputName, cp.Step) || !cp.LoraFileIdentity.Valid() || seen[key] {
			return loratraining.CheckpointsResponse{}, errors.New("invalid checkpoint inventory")
		}
		seen[key] = true
		result.Checkpoints = append(result.Checkpoints, loratraining.CheckpointInspection{TrainingCheckpoint: cp, State: "unavailable"})
	}
	if len(result.Checkpoints) == 0 {
		return result, nil
	}
	job, err := os.OpenRoot(controller.jobDir(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			for i := range result.Checkpoints {
				result.Checkpoints[i].State = "missing"
			}
		}
		return result, nil
	}
	defer job.Close()
	for _, name := range []string{"data", "data/checkpoints"} {
		info, err := job.Lstat(name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				for i := range result.Checkpoints {
					result.Checkpoints[i].State = "missing"
				}
			}
			return result, nil
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			for i := range result.Checkpoints {
				result.Checkpoints[i].State = "changed"
			}
			return result, nil
		}
	}
	dir, err := job.OpenRoot("data/checkpoints")
	if err != nil {
		return result, nil
	}
	defer dir.Close()
	for i := range result.Checkpoints {
		cp := &result.Checkpoints[i]
		if err := ctx.Err(); err != nil {
			return loratraining.CheckpointsResponse{}, err
		}
		info, err := dir.Lstat(cp.Name)
		if errors.Is(err, os.ErrNotExist) {
			cp.State = "missing"
			continue
		}
		if err != nil {
			continue
		}
		if !info.Mode().IsRegular() {
			cp.State = "changed"
			continue
		}
		identity, err := inspectTrainingCheckpoint(ctx, dir, record.Spec.OutputName, cp.Step, record.Spec.MaxSteps)
		if ctx.Err() != nil {
			return loratraining.CheckpointsResponse{}, ctx.Err()
		}
		if errors.Is(err, os.ErrPermission) {
			continue
		}
		if err != nil || identity != cp.LoraFileIdentity {
			cp.State = "changed"
		} else {
			cp.State = "verified"
		}
	}
	return result, nil
}

func (server *Server) handleCheckpoints(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	result, err := server.controller.InspectCheckpoints(r.Context(), id)
	if errors.Is(err, os.ErrNotExist) {
		writeCodedError(w, http.StatusNotFound, "job_not_found", "Задание не найдено.")
		return
	}
	if errors.Is(err, ErrJobNotTerminal) {
		writeError(w, http.StatusConflict, "Проверка checkpoints пока недоступна.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Не удалось проверить checkpoints.")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
