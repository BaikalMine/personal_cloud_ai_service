package trainingagent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"ai-access-gateway/internal/loratraining"
)

// The strict inequality also prevents a fourth step file at the final step.
func checkpointInterval(maxSteps int) int { return maxSteps/4 + 1 }

// Called only after the trainer has exited, while execute holds storageMu.
func collectTrainingCheckpoints(ctx context.Context, jobDir string, spec loratraining.JobSpec) ([]loratraining.TrainingCheckpoint, error) {
	if !spec.SaveCheckpoints || spec.MaxSteps < 100 || spec.MaxSteps > 5000 || !outputNamePattern.MatchString(spec.OutputName) {
		return nil, errors.New("invalid checkpoint configuration")
	}
	source, err := os.OpenRoot(filepath.Join(jobDir, "output"))
	if err != nil {
		return nil, err
	}
	defer source.Close()
	job, err := os.OpenRoot(jobDir)
	if err != nil {
		return nil, err
	}
	defer job.Close()
	// Refuse pre-existing paths instead of replacing data we do not own.
	if err := job.Mkdir("data", 0700); err != nil {
		return nil, err
	}
	if err := job.Mkdir("data/checkpoints", 0700); err != nil {
		return nil, err
	}
	dest, err := job.OpenRoot("data/checkpoints")
	if err != nil {
		return nil, err
	}
	defer dest.Close()
	var result []loratraining.TrainingCheckpoint
	for step := checkpointInterval(spec.MaxSteps); step < spec.MaxSteps; step += checkpointInterval(spec.MaxSteps) {
		name := fmt.Sprintf("%s-step%08d.safetensors", spec.OutputName, step)
		if _, err := source.Lstat(name); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		identity, err := inspectTrainingCheckpoint(ctx, source, spec.OutputName, step, spec.MaxSteps)
		if err != nil {
			return nil, err
		}
		input, err := source.Open(name)
		if err != nil {
			return nil, err
		}
		temporary := name + ".partial"
		output, err := dest.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			input.Close()
			return nil, err
		}
		n, digest, copyErr := backupDigest(ctx, output, input)
		syncErr := output.Sync()
		closeErr := errors.Join(output.Close(), input.Close())
		if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
			return nil, err
		}
		if n != identity.Bytes || digest != identity.SHA256 {
			return nil, errors.New("checkpoint changed during copy")
		}
		// Link publishes without replacing a concurrently created destination.
		if err := dest.Link(temporary, name); err != nil {
			return nil, err
		}
		if err := dest.Remove(temporary); err != nil {
			return nil, err
		}
		copied, err := inspectTrainingCheckpoint(ctx, dest, spec.OutputName, step, spec.MaxSteps)
		if err != nil || copied != identity {
			return nil, errors.Join(err, errors.New("checkpoint copy verification failed"))
		}
		result = append(result, loratraining.TrainingCheckpoint{Step: step, LoraFileIdentity: identity})
	}
	return result, nil
}

func (controller *Controller) setCheckpointInventory(id string, checkpoints []loratraining.TrainingCheckpoint, recovery bool) error {
	controller.mu.Lock()
	defer controller.mu.Unlock()
	record := controller.jobs[id]
	if record == nil {
		return os.ErrNotExist
	}
	old := record.Status
	record.Status.Checkpoints = append([]loratraining.TrainingCheckpoint(nil), checkpoints...)
	record.Status.CheckpointRecoveryRequired = recovery
	if err := controller.persist(record); err != nil {
		record.Status = old
		return err
	}
	return nil
}
