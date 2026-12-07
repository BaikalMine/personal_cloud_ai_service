package trainingagent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

// Validate the exact inventory, not just files that happen to be present.
func checkpointBackupRoot(root *os.Root, record *jobRecord) (*os.Root, error) {
	cps := record.Status.Checkpoints
	if len(cps) > 3 || (len(cps) > 0 && !record.Spec.SaveCheckpoints) {
		return nil, errors.New("invalid checkpoint inventory")
	}
	if record.Spec.SaveCheckpoints && (record.Spec.MaxSteps < 100 || record.Spec.MaxSteps > 5000 || !outputNamePattern.MatchString(record.Spec.OutputName)) {
		return nil, errors.New("invalid checkpoint configuration")
	}
	if !record.Spec.SaveCheckpoints {
		return nil, nil
	}
	base := path.Join("jobs", record.Status.ID)
	for _, part := range []string{"data", "data/checkpoints"} {
		info, err := root.Lstat(path.Join(base, part))
		if errors.Is(err, os.ErrNotExist) && len(cps) == 0 {
			return nil, nil
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("checkpoint directory missing or unsafe")
		}
	}
	dir, err := root.OpenRoot(path.Join(base, "data/checkpoints"))
	if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil || len(entries) != len(cps) {
		dir.Close()
		return nil, errors.New("checkpoint directory contains incomplete or unlisted files")
	}
	expected := make(map[string]bool)
	for _, cp := range cps {
		if cp.Step <= 0 || cp.Step >= record.Spec.MaxSteps || cp.Step%checkpointInterval(record.Spec.MaxSteps) != 0 || cp.Name != fmt.Sprintf("%s-step%08d.safetensors", record.Spec.OutputName, cp.Step) || !cp.LoraFileIdentity.Valid() || expected[strings.ToLower(cp.Name)] {
			dir.Close()
			return nil, errors.New("invalid checkpoint inventory entry")
		}
		expected[strings.ToLower(cp.Name)] = true
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !expected[strings.ToLower(entry.Name())] {
			dir.Close()
			return nil, errors.New("unsafe or unlisted checkpoint file")
		}
	}
	return dir, nil
}

func backupCheckpoints(ctx context.Context, root *os.Root, record *jobRecord, add func(string, io.Reader) (TrainingBackupFile, error)) error {
	dir, err := checkpointBackupRoot(root, record)
	if err != nil || dir == nil {
		return err
	}
	defer dir.Close()
	for _, cp := range record.Status.Checkpoints {
		identity, err := inspectTrainingCheckpoint(ctx, dir, record.Spec.OutputName, cp.Step, record.Spec.MaxSteps)
		if err != nil || identity != cp.LoraFileIdentity {
			return errors.New("checkpoint missing or changed before backup")
		}
		file, err := dir.Open(cp.Name)
		if err != nil {
			return err
		}
		item, err := add(path.Join("jobs", record.Status.ID, "data/checkpoints", cp.Name), file)
		closeErr := file.Close()
		if err != nil || closeErr != nil || item.Bytes != cp.Bytes || item.SHA256 != cp.SHA256 {
			return errors.New("checkpoint changed during backup")
		}
		after, err := inspectTrainingCheckpoint(ctx, dir, record.Spec.OutputName, cp.Step, record.Spec.MaxSteps)
		if err != nil || after != cp.LoraFileIdentity {
			return errors.New("checkpoint changed after backup")
		}
	}
	return nil
}

func validateRestoredCheckpoints(ctx context.Context, root *os.Root, record *jobRecord, seen, checkpointFiles map[string]bool) error {
	dir, err := checkpointBackupRoot(root, record)
	if err != nil || dir == nil {
		return err
	}
	defer dir.Close()
	for _, cp := range record.Status.Checkpoints {
		name := strings.ToLower(path.Join("jobs", record.Status.ID, "data/checkpoints", cp.Name))
		if !seen[name] || checkpointFiles[name] {
			return errors.New("checkpoint missing from manifest or duplicated")
		}
		identity, err := inspectTrainingCheckpoint(ctx, dir, record.Spec.OutputName, cp.Step, record.Spec.MaxSteps)
		if err != nil || identity != cp.LoraFileIdentity {
			return errors.New("restored checkpoint differs from inventory")
		}
		checkpointFiles[name] = true
	}
	return nil
}
