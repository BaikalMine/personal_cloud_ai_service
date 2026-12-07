package trainingagent

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"ai-access-gateway/internal/loratraining"
)

func comparisonFrameName(caseIndex, step int) string {
	return fmt.Sprintf("case-%02d-step-%08d.png", caseIndex, step)
}

func (controller *Controller) startComparisonFrame(id string, caseIndex, step int) {
	controller.mu.Lock()
	if record := controller.jobs[id]; record != nil {
		record.Status.ComparisonActiveStep = step
	}
	controller.mu.Unlock()
	controller.comparisonLog(id, fmt.Sprintf("Тест %d, шаг %d: генерация началась.", caseIndex, step))
}

func (controller *Controller) recordComparisonFrame(id string, total int, frame *loratraining.CheckpointFrame) error {
	controller.mu.Lock()
	defer controller.mu.Unlock()
	current := controller.jobs[id]
	if current == nil {
		return os.ErrNotExist
	}
	record := cloneRecord(current)
	record.cancel = current.cancel
	record.Status.ComparisonFrameTotal = total
	if frame != nil {
		record.Status.ComparisonFrames = append(record.Status.ComparisonFrames, *frame)
		record.Status.ComparisonActiveStep = 0
		record.Status.Message = fmt.Sprintf("Тестовые кадры: %d из %d.", len(record.Status.ComparisonFrames), total)
	}
	if phase := currentPhase(record); phase != nil && phase.Key == "render" && phase.Outcome == "" {
		phase.Done, phase.Total, phase.ActivityAt = len(record.Status.ComparisonFrames), total, time.Now().UTC()
	}
	if err := controller.persist(record); err != nil {
		return err
	}
	controller.jobs[id] = record
	if frame != nil {
		controller.consoleLine(id, record.Status.Message)
	}
	return nil
}

func (controller *Controller) saveComparisonFrame(id string, total int, render checkpointRender) error {
	dir := filepath.Join(controller.jobDir(id), "comparison-frames")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	frame := loratraining.CheckpointFrame{Case: render.Case, Step: render.Step, Seed: render.Seed}
	if err := copyFileAtomic(render.Image, filepath.Join(dir, comparisonFrameName(frame.Case, frame.Step))); err != nil {
		return err
	}
	if err := controller.recordComparisonFrame(id, total, &frame); err != nil {
		return err
	}
	controller.comparisonLog(id, fmt.Sprintf("Тест %d, шаг %d: кадр готов за %s.", frame.Case, frame.Step, render.Elapsed.Round(time.Second)))
	return nil
}

func (controller *Controller) comparisonLog(id, line string) {
	line = "[Сравнение LoRA] " + line
	if f, err := os.OpenFile(filepath.Join(controller.jobDir(id), "training.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640); err == nil {
		_, _ = fmt.Fprintln(f, line)
		_ = f.Close()
	}
	controller.consoleLine(id, line)
	controller.mu.Lock()
	defer controller.mu.Unlock()
	if record := controller.jobs[id]; record != nil {
		if phase := currentPhase(record); phase != nil && phase.Outcome == "" {
			phase.ActivityAt = time.Now().UTC()
		}
		record.Status.LogTail = append(record.Status.LogTail, line)
		if len(record.Status.LogTail) > 80 {
			record.Status.LogTail = append([]string(nil), record.Status.LogTail[len(record.Status.LogTail)-80:]...)
		}
		_ = controller.persist(record)
	}
}

func (server *Server) handleComparisonFrame(w http.ResponseWriter, r *http.Request, id string, caseIndex, step int) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	status, err := server.controller.Status(id)
	if err != nil || status.ExecutionUnconfirmed || !slices.ContainsFunc(status.ComparisonFrames, func(frame loratraining.CheckpointFrame) bool {
		return frame.Case == caseIndex && frame.Step == step
	}) {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(server.controller.jobDir(id))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	file, err := root.Open(filepath.Join("comparison-frames", comparisonFrameName(caseIndex, step)))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > loratraining.MaxCheckpointFrameBytes {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = file.WriteTo(w)
}
