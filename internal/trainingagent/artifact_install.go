package trainingagent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ai-access-gateway/internal/domain"
	"ai-access-gateway/internal/loratraining"
)

// Historical files stay flat. Count only completed artifact records in this
// series; neither a cancelled job nor an unrelated loose file is a version.
func (c *Controller) firstArtifactVersion(spec loratraining.JobSpec, family string) int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	next := 1
	for _, r := range c.jobs {
		if r == nil || r.Spec.Owner != spec.Owner || r.Spec.OutputName != spec.OutputName ||
			r.Status.State != "completed" || r.Status.ArtifactBytes <= 0 || r.ArtifactPath == "" {
			continue
		}
		rel, err := loratraining.ArtifactRelativeName(spec.Owner, family, r.Status.ArtifactName)
		if err == nil && backupFileKey(r.ArtifactPath) == backupFileKey(filepath.Join(c.config.ComfyLoraDir, filepath.FromSlash(rel))) {
			next++
		}
	}
	return next
}

func (c *Controller) installVersionedArtifact(ctx context.Context, spec loratraining.JobSpec, family, source string, identity domain.LoraFileIdentity) (string, error) {
	if !outputNamePattern.MatchString(spec.OutputName) {
		return "", errors.New("invalid output name")
	}
	next := c.firstArtifactVersion(spec, family)
	name := func(n int) string { return fmt.Sprintf("%s.v%03d.safetensors", spec.OutputName, n) }
	rel, err := loratraining.ArtifactRelativeName(spec.Owner, family, name(next))
	if err != nil {
		return "", err
	}
	seriesDir := filepath.Dir(filepath.Dir(filepath.FromSlash(rel)))
	series, err := openArtifactSeries(c.config.ComfyLoraDir, seriesDir)
	if err != nil {
		return "", err
	}
	defer series.Close()
	for ; next <= 999999; next++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		version := fmt.Sprintf("v%03d", next)
		if err := series.Mkdir(version, 0750); errors.Is(err, os.ErrExist) {
			continue // Also skips occupied, empty or interrupted reservations.
		} else if err != nil {
			return "", err
		}
		dir, err := series.OpenRoot(version)
		if err != nil {
			return "", err
		}
		filename := name(next)
		err = publishAdapter(ctx, dir, filename, source, identity)
		dir.Close()
		if err != nil {
			_ = series.Remove(version) // Only removes an empty directory.
			return "", err
		}
		return filepath.Join(c.config.ComfyLoraDir, seriesDir, version, filename), nil
	}
	return "", errors.New("adapter version range exhausted")
}

// Open one directory at a time, refusing symlinks even to another owner's
// series inside the LoRA root.
func openArtifactSeries(base, relative string) (*os.Root, error) {
	dir, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	for _, component := range strings.Split(filepath.ToSlash(relative), "/") {
		err := dir.Mkdir(component, 0750)
		if err != nil && !errors.Is(err, os.ErrExist) {
			dir.Close()
			return nil, err
		}
		info, err := dir.Lstat(component)
		if err != nil || !info.IsDir() {
			dir.Close()
			return nil, errors.Join(err, errors.New("invalid artifact directory"))
		}
		child, err := dir.OpenRoot(component)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = child
	}
	return dir, nil
}

func publishAdapter(ctx context.Context, dir *os.Root, name, source string, identity domain.LoraFileIdentity) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	temp := name + ".partial"
	target, err := dir.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
	if err != nil {
		return err
	}
	defer dir.Remove(temp)
	n, digest, copyErr := backupDigest(ctx, target, input)
	if err := errors.Join(copyErr, target.Sync(), target.Close(), ctx.Err()); err != nil {
		return err
	}
	if n != identity.Bytes || digest != identity.SHA256 {
		return errors.New("adapter changed before publication")
	}
	return publishAdapterNoReplace(dir, temp, name)
}
